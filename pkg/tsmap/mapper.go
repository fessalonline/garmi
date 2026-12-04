// Package tsmap compiles and type-checks the TypeScript of a Garmi project
// with the native TypeScript 7.1 compiler (ADR 0008), without Node.js.
//
// A `script: ts` page becomes a TypeScript module (gox.GenerateTS): the
// page's <script lang="ts"> blocks plus a render function that holds its
// {{ }} and {% %} code. The module is written to dist/ts/gox/<page>.gox.ts
// and compiled with the project's .ts files in one `tsc -p` run;
// diagnostics in a generated module are mapped back to the .gox line and
// column.
package tsmap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/fessalonline/garmi/pkg/gox"
)

// Project-relative paths of the files tsmap writes.
const (
	// GenDir holds the generated modules of `script: ts` pages.
	GenDir = "dist/ts/gox"
	// ConfigFile is the tsconfig.json of the project's TypeScript.
	ConfigFile = "dist/ts/tsconfig.json"
	// DeclFile declares the "garmi" module (gox.TSDeclarations).
	DeclFile = "dist/ts/garmi.d.ts"
	// OtherConfigFile checks the project's other .ts files (Project.Other).
	OtherConfigFile = "dist/ts/tsconfig.other.json"
	// OutDir receives the compiled CommonJS modules.
	OutDir = "dist/ssr/ts"
)

// Page is a `script: ts` page presented to the compiler.
type Page struct {
	// Display is the name used in diagnostics, e.g. "pages/stats.gox".
	Display string
	// Rel is the project-relative path of the .gox file.
	Rel string
	// Path is the absolute path of the generated module:
	// <project>/dist/ts/gox/<rel>.ts.
	Path   string
	Module *gox.TSModule
}

// NewPage builds the module of doc, whose file is rel (slash-separated,
// relative to projectDir).
func NewPage(doc *gox.Document, projectDir, rel, display string) (*Page, error) {
	m, err := gox.GenerateTS(doc)
	if err != nil {
		return nil, err
	}
	return &Page{
		Display: display,
		Rel:     rel,
		Path:    filepath.Join(projectDir, filepath.FromSlash(GenDir), filepath.FromSlash(rel)+".ts"),
		Module:  m,
	}, nil
}

// Project is the TypeScript of one Garmi project, compiled as one program.
type Project struct {
	// Dir is the absolute project directory.
	Dir   string
	Pages []*Page
	// Files are absolute paths of the .ts files that run on the server: .ts
	// templates and what they import. They are compiled for goja.
	Files []string
	// Other are absolute paths of the project's other .ts files (browser
	// code, generated client types). They are only type-checked, with the
	// ES2022 and DOM declarations, in a second program.
	Other []string
}

// Config is the tsconfig.json Garmi compiles with. Templates run in goja,
// so the target is ES2017 and modules are CommonJS; `types: []` keeps
// @types packages out, and the lib declarations are those embedded in the
// compiler.
func (p *Project) Config() ([]byte, error) {
	cfgDir := filepath.Join(p.Dir, filepath.FromSlash(filepath.Dir(ConfigFile)))
	rel := func(abs string) string {
		r, err := filepath.Rel(cfgDir, abs)
		if err != nil {
			return filepath.ToSlash(abs)
		}
		return filepath.ToSlash(r)
	}
	files := []string{filepath.Base(DeclFile)}
	for _, pg := range p.Pages {
		files = append(files, rel(pg.Path))
	}
	for _, f := range p.Files {
		files = append(files, rel(f))
	}
	sort.Strings(files[1:])
	cfg := map[string]any{
		"compilerOptions": map[string]any{
			"strict":                           true,
			"target":                           "es2017",
			"module":                           "commonjs",
			"lib":                              []string{"es2017"},
			"types":                            []string{},
			"skipLibCheck":                     true,
			"noEmitOnError":                    true,
			"newLine":                          "lf",
			"rootDir":                          rel(p.Dir),
			"outDir":                           rel(filepath.Join(p.Dir, filepath.FromSlash(OutDir))),
			"forceConsistentCasingInFileNames": true,
		},
		"files": files,
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// OtherConfig is the tsconfig.json of Project.Other: strict, ES2022 with the
// DOM, bundler module resolution, check only.
func (p *Project) OtherConfig() ([]byte, error) {
	cfgDir := filepath.Join(p.Dir, filepath.FromSlash(filepath.Dir(OtherConfigFile)))
	var files []string
	for _, f := range p.Other {
		r, err := filepath.Rel(cfgDir, f)
		if err != nil {
			return nil, err
		}
		files = append(files, filepath.ToSlash(r))
	}
	sort.Strings(files)
	b, err := json.MarshalIndent(map[string]any{
		"compilerOptions": map[string]any{
			"strict": true, "noEmit": true, "skipLibCheck": true,
			"target": "es2022", "module": "esnext", "moduleResolution": "bundler",
		},
		"files": files,
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// Write writes the generated page modules, the "garmi" declarations and
// tsconfig.json. Modules of pages that no longer exist are removed.
func (p *Project) Write() error {
	if err := os.RemoveAll(filepath.Join(p.Dir, filepath.FromSlash(GenDir))); err != nil {
		return err
	}
	write := func(path string, b []byte) error {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, b, 0o644)
	}
	for _, pg := range p.Pages {
		if err := write(pg.Path, []byte(pg.Module.Source)); err != nil {
			return err
		}
	}
	if err := write(filepath.Join(p.Dir, filepath.FromSlash(DeclFile)), []byte(gox.TSDeclarations)); err != nil {
		return err
	}
	cfg, err := p.Config()
	if err != nil {
		return err
	}
	if err := write(filepath.Join(p.Dir, filepath.FromSlash(ConfigFile)), cfg); err != nil {
		return err
	}
	other := filepath.Join(p.Dir, filepath.FromSlash(OtherConfigFile))
	if len(p.Other) == 0 {
		if err := os.Remove(other); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if cfg, err = p.OtherConfig(); err != nil {
		return err
	}
	return write(other, cfg)
}

// Emitted returns the absolute path of the JavaScript compiled from a
// source file of the project (a page's generated module or a .ts file).
func (p *Project) Emitted(src string) string {
	r, err := filepath.Rel(p.Dir, src)
	if err != nil {
		return ""
	}
	return filepath.Join(p.Dir, filepath.FromSlash(OutDir), strings.TrimSuffix(r, ".ts")+".js")
}

// Compile writes the project (Write) and runs `tsc -p dist/ts/tsconfig.json
// --pretty false`, with --noEmit unless emit is set; when checking, Other is
// checked too, with its own tsconfig. tsc is the command that runs the
// compiler. It returns the diagnostics in .gox and .ts coordinates; with
// errors, nothing is emitted (noEmitOnError).
func (p *Project) Compile(ctx context.Context, tsc []string, emit bool) ([]Diagnostic, error) {
	if err := p.Write(); err != nil {
		return nil, err
	}
	var diags []Diagnostic
	if len(p.Pages) > 0 || len(p.Files) > 0 {
		d, err := p.run(ctx, tsc, ConfigFile, !emit)
		if err != nil {
			return nil, err
		}
		diags = d
	}
	if !emit && len(p.Other) > 0 {
		d, err := p.run(ctx, tsc, OtherConfigFile, false)
		if err != nil {
			return nil, err
		}
		diags = append(diags, d...)
		sortDiagnostics(diags)
	}
	return diags, nil
}

func (p *Project) run(ctx context.Context, tsc []string, config string, noEmit bool) ([]Diagnostic, error) {
	args := append(append([]string{}, tsc[1:]...), "-p", filepath.FromSlash(config), "--pretty", "false")
	if noEmit {
		args = append(args, "--noEmit")
	}
	cmd := exec.CommandContext(ctx, tsc[0], args...)
	cmd.Dir = p.Dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	runErr := cmd.Run()
	diags := ParseDiagnostics(out.String(), p.Dir, p.Pages)
	var exit *exec.ExitError
	switch {
	case runErr == nil:
		return diags, nil
	case errors.As(runErr, &exit) && len(diags) > 0:
		return diags, nil
	default:
		return nil, fmt.Errorf("tsc: %w: %s", runErr, strings.TrimSpace(out.String()))
	}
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
	var s string
	if d.File == "" {
		s = fmt.Sprintf("%s TS%d: %s", d.Severity, d.Code, d.Message)
	} else {
		s = fmt.Sprintf("%s:%d:%d: %s TS%d: %s", d.File, d.Line, d.Col, d.Severity, d.Code, d.Message)
	}
	if d.Generated {
		s += " (in generated page code)"
	}
	return s
}

var (
	diagLine   = regexp.MustCompile(`^(.+)\((\d+),(\d+)\): (error|warning|message|suggestion) TS(\d+): (.*)$`)
	globalLine = regexp.MustCompile(`^(error|warning|message) TS(\d+): (.*)$`)
)

// ParseDiagnostics parses `tsc --pretty false` output. File names are
// resolved against dir; positions in a page's generated module are mapped
// back to its .gox file, and other files are shown relative to dir.
// Indented lines continue the previous message.
func ParseDiagnostics(output, dir string, pages []*Page) []Diagnostic {
	byPath := map[string]*Page{}
	for _, p := range pages {
		byPath[filepath.Clean(p.Path)] = p
	}
	var out []Diagnostic
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := diagLine.FindStringSubmatch(line); m != nil {
			ln, _ := strconv.Atoi(m[2])
			col, _ := strconv.Atoi(m[3])
			code, _ := strconv.Atoi(m[5])
			out = append(out, locate(m[1], ln, col, dir, byPath, Diagnostic{Code: code, Severity: m[4], Message: m[6]}))
			continue
		}
		if m := globalLine.FindStringSubmatch(line); m != nil {
			code, _ := strconv.Atoi(m[2])
			out = append(out, Diagnostic{Code: code, Severity: m[1], Message: m[3]})
			continue
		}
		if len(out) > 0 && (line[0] == ' ' || line[0] == '\t') {
			out[len(out)-1].Message += "\n" + strings.TrimRight(line, " \t")
		}
	}
	sortDiagnostics(out)
	return out
}

func sortDiagnostics(out []Diagnostic) {
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Col < out[j].Col
	})
}

// locate fills the file and position of d; line and col are tsc's 1-based
// line and UTF-16 column.
func locate(file string, line, col int, dir string, pages map[string]*Page, d Diagnostic) Diagnostic {
	abs := filepath.FromSlash(file)
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(dir, abs)
	}
	abs = filepath.Clean(abs)
	if p, ok := pages[abs]; ok {
		pos := p.Module.ToSource(ByteOffset(p.Module.Source, line-1, col-1))
		d.File, d.Line, d.Col, d.Generated = p.Display, pos.Line, pos.Col, !pos.Mapped
		return d
	}
	d.File, d.Line, d.Col = filepath.ToSlash(file), line, col
	if r, err := filepath.Rel(dir, abs); err == nil && !strings.HasPrefix(r, "..") {
		d.File = filepath.ToSlash(r)
	}
	if src, err := os.ReadFile(abs); err == nil {
		off := ByteOffset(string(src), line-1, col-1)
		d.Col = off - (strings.LastIndexByte(string(src[:off]), '\n') + 1) + 1
	}
	return d
}

// Errors counts the diagnostics of severity error.
func Errors(diags []Diagnostic) int {
	n := 0
	for _, d := range diags {
		if d.Severity == "error" {
			n++
		}
	}
	return n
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
