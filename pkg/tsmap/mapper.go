// Package tsmap is the TypeScript 7.1 content mapper for .gox files.
//
// A `script: ts` page becomes a virtual TypeScript module (gox.GenerateTS):
// the page's <script lang="ts"> blocks plus a render function that holds its
// {{ }} and {% %} code. The virtual module is presented to the TypeScript
// 7.1 snapshot API (typescript/sync) through host filesystem callbacks, in a
// separate Node.js process (Session), and diagnostics are mapped back to
// .gox line/column. The same process transpiles pages for the goja runtime.
package tsmap

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/fessalonline/garmi/pkg/gox"
)

// Page is a `script: ts` page presented to the compiler.
type Page struct {
	// Display is the name used in diagnostics, e.g. "pages/stats.gox".
	Display string
	// VirtualPath is the absolute path of the virtual module: <page>.gox.ts.
	VirtualPath string
	Module      *gox.TSModule
}

// NewPage builds the virtual module of doc, whose file is at absPath.
func NewPage(doc *gox.Document, absPath, display string) (*Page, error) {
	m, err := gox.GenerateTS(doc)
	if err != nil {
		return nil, err
	}
	return &Page{Display: display, VirtualPath: absPath + ".ts", Module: m}, nil
}

// Diagnostic is a TypeScript diagnostic in .gox (or .ts) coordinates.
type Diagnostic struct {
	File     string `json:"file"`
	Line     int    `json:"line"` // 1-based
	Col      int    `json:"col"`  // 1-based, bytes
	Code     int    `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	// Generated is true when TypeScript reported a position in the page
	// scaffolding rather than in code from the .gox file.
	Generated bool `json:"generated,omitempty"`
}

func (d Diagnostic) String() string {
	s := fmt.Sprintf("%s:%d:%d: %s TS%d: %s", d.File, d.Line, d.Col, d.Severity, d.Code, d.Message)
	if d.Generated {
		s += " (in generated page code)"
	}
	return s
}

func severity(category int) string {
	switch category {
	case 0:
		return "warning"
	case 1:
		return "error"
	case 2:
		return "suggestion"
	}
	return "message"
}

// Checker type-checks pages and standalone .ts files in one program.
type Checker struct {
	Session *Session
	// Options defaults to DefaultCheckOptions.
	Options CompilerOptions
}

// Check returns the diagnostics of pages and tsFiles (absolute paths);
// display maps a .ts path to its name in diagnostics.
func (c *Checker) Check(pages []*Page, tsFiles []string, display func(string) string) ([]Diagnostic, error) {
	opts := c.Options
	if opts == nil {
		opts = DefaultCheckOptions
	}
	byPath := map[string]*Page{}
	var files []VirtualFile
	var roots []string
	for _, p := range pages {
		byPath[p.VirtualPath] = p
		files = append(files, VirtualFile{Path: p.VirtualPath, Content: p.Module.Source})
		roots = append(roots, p.VirtualPath)
	}
	roots = append(roots, tsFiles...)
	sort.Strings(roots)
	raws, err := c.Session.Check(files, roots, opts)
	if err != nil {
		return nil, err
	}
	out := make([]Diagnostic, 0, len(raws))
	for _, r := range raws {
		out = append(out, mapDiagnostic(r, byPath, display))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		return out[i].Line < out[j].Line
	})
	return out, nil
}

func mapDiagnostic(r RawDiagnostic, pages map[string]*Page, display func(string) string) Diagnostic {
	d := Diagnostic{Code: r.Code, Severity: severity(r.Category), Message: r.Text}
	if p, ok := pages[r.File]; ok {
		pos := p.Module.ToSource(ByteOffset(p.Module.Source, r.Line, r.Character))
		d.File, d.Line, d.Col, d.Generated = p.Display, pos.Line, pos.Col, !pos.Mapped
		return d
	}
	d.File, d.Line, d.Col = r.File, r.Line+1, r.Character+1
	if display != nil && r.File != "" {
		d.File = display(r.File)
	}
	if src, err := os.ReadFile(r.File); err == nil {
		off := ByteOffset(string(src), r.Line, r.Character)
		d.Col = off - (strings.LastIndexByte(string(src[:off]), '\n') + 1) + 1
	}
	return d
}

// TypeAt returns the type of the TypeScript code at a 1-based .gox line and
// byte column. The page must have been part of the last Check.
func (c *Checker) TypeAt(p *Page, line, col int) (string, error) {
	off, ok := p.Module.ToGenerated(line, col)
	if !ok {
		return "", fmt.Errorf("%s:%d:%d is not inside TypeScript code", p.Display, line, col)
	}
	return c.Session.TypeAt(p.VirtualPath, UTF16Offset(p.Module.Source, off))
}

// Transpile compiles a page to the CommonJS JavaScript the goja runtime
// loads, prefixed with gox.CompiledJSHeader.
func Transpile(s *Session, p *Page) ([]byte, error) {
	js, raws, err := s.Transpile(p.Module.Source, p.VirtualPath, CompilerOptions{
		"module": ModuleCommonJS, "target": TargetES2017,
	})
	if err != nil {
		return nil, err
	}
	var errs []string
	for _, r := range raws {
		if r.Category == 1 {
			errs = append(errs, mapDiagnostic(r, map[string]*Page{p.VirtualPath: p}, nil).String())
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return []byte(gox.CompiledJSHeader(p.Module.Doc) + js), nil
}

// ByteOffset converts a 0-based line and UTF-16 character to a byte offset.
func ByteOffset(src string, line, character int) int {
	off := 0
	for l := 0; l < line; l++ {
		i := strings.IndexByte(src[off:], '\n')
		if i < 0 {
			return len(src)
		}
		off += i + 1
	}
	units := 0
	for off < len(src) && units < character && src[off] != '\n' {
		r, size := utf8.DecodeRuneInString(src[off:])
		units += utf16.RuneLen(r)
		off += size
	}
	return off
}

// UTF16Offset converts a byte offset to a UTF-16 code-unit offset.
func UTF16Offset(src string, off int) int {
	units := 0
	for _, r := range src[:off] {
		units += utf16.RuneLen(r)
	}
	return units
}
