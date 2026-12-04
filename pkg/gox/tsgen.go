package gox

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// TypeScript mode (`script: ts`)
//
// In a `script: ts` page the code inside {{ }} and {% %} is TypeScript, and
// <script lang="ts"> blocks hold module-level declarations (helpers, an
// optional `interface Props`). The page compiles to one TypeScript module:
//
//	<script blocks, verbatim>
//	export function render(props: Props, __out: GoxOut): void {
//	  __out.text("<h1>");          // text
//	  __out.expr((props.title));   // {{ props.title }}, HTML-escaped
//	  for (const u of props.users) {   // {% for (const u of props.users) { %}
//	  ...
//	}
//
// The same module is type-checked by the native TypeScript 7.1 compiler
// (pkg/tsmap) and, transpiled to JavaScript, executed by the goja runtime.
// TSModule.Map translates positions in the module back to the .gox file.

// TSMapping maps a byte range of the generated module to the .gox source.
type TSMapping struct {
	GenOffset int // byte offset in TSModule.Source
	SrcOffset int // byte offset in Document.Source
	Len       int // bytes; the text is identical on both sides
}

// TSModule is the TypeScript module generated for a `script: ts` document.
type TSModule struct {
	Doc      *Document
	Source   string
	Mappings []TSMapping // sorted by GenOffset
}

var propsDecl = regexp.MustCompile(`(?m)^\s*(export\s+)?(interface|type)\s+Props\b`)

// tsPrelude is appended after the page code. It is ordinary TypeScript, so
// the runtime and the type checker see the same definitions.
const tsPrelude = `
interface GoxOut {
  text(s: string): void;
  expr(v: unknown): void;
}
/** raw marks a value as trusted HTML: {{ raw(html) }} is not escaped. */
function raw(v: unknown): { readonly __goxRaw: string } {
  return { __goxRaw: String(v) };
}
`

// GenerateTS builds the TypeScript module for a `script: ts` document.
func GenerateTS(doc *Document) (*TSModule, error) {
	if doc.Frontmatter.Script != ScriptTS {
		return nil, fmt.Errorf("gox: %s is not a `script: ts` page", doc.Name)
	}
	m := &TSModule{Doc: doc}
	var b strings.Builder
	mapped := func(content string, srcOffset int) {
		m.Mappings = append(m.Mappings, TSMapping{GenOffset: b.Len(), SrcOffset: srcOffset, Len: len(content)})
		b.WriteString(content)
	}
	hasProps := false
	for _, s := range doc.Segments {
		if s.Kind != SegScript {
			continue
		}
		if propsDecl.MatchString(s.Content) {
			hasProps = true
		}
		mapped(s.Content, s.ContentOffset)
		b.WriteString("\n")
	}
	if !hasProps {
		b.WriteString("type Props = Record<string, any>;\n")
	}
	b.WriteString("export function render(props: Props, __out: GoxOut): void {\n")
	for _, s := range doc.Segments {
		switch s.Kind {
		case SegText:
			if s.Raw == "" {
				continue
			}
			lit, _ := json.Marshal(s.Raw)
			b.WriteString("__out.text(")
			b.Write(lit)
			b.WriteString(");\n")
		case SegExpr:
			if strings.TrimSpace(s.Content) == "" {
				return nil, &Error{File: doc.Name, Line: s.Line, Col: s.Col, Msg: "empty expression"}
			}
			b.WriteString("__out.expr((")
			mapped(s.Content, s.ContentOffset)
			b.WriteString("));\n")
		case SegStmt:
			mapped(s.Content, s.ContentOffset)
			b.WriteString("\n")
		}
	}
	b.WriteString("}\n")
	b.WriteString(tsPrelude)
	m.Source = b.String()
	return m, nil
}

// SourcePos is a 1-based line and byte column in the .gox file.
type SourcePos struct {
	Line, Col int
	// Mapped is false when the position is in generated scaffolding; Line and
	// Col then point at the start of the nearest preceding mapped range.
	Mapped bool
}

// ToSource maps a byte offset in the generated module to the .gox file.
func (m *TSModule) ToSource(genOffset int) SourcePos {
	i := sort.Search(len(m.Mappings), func(i int) bool { return m.Mappings[i].GenOffset > genOffset }) - 1
	if i < 0 {
		return SourcePos{Line: m.Doc.BodyLine, Col: 1}
	}
	mp := m.Mappings[i]
	if genOffset <= mp.GenOffset+mp.Len {
		l, c := lineCol(m.Doc.Source, mp.SrcOffset+genOffset-mp.GenOffset)
		return SourcePos{Line: l, Col: c, Mapped: true}
	}
	l, c := lineCol(m.Doc.Source, mp.SrcOffset)
	return SourcePos{Line: l, Col: c}
}

// ToGenerated maps a 1-based line and byte column in the .gox file to a byte
// offset in the generated module. ok is false outside TypeScript code.
func (m *TSModule) ToGenerated(line, col int) (int, bool) {
	off, ok := offsetOf(m.Doc.Source, line, col)
	if !ok {
		return 0, false
	}
	for _, mp := range m.Mappings {
		if off >= mp.SrcOffset && off <= mp.SrcOffset+mp.Len {
			return mp.GenOffset + off - mp.SrcOffset, true
		}
	}
	return 0, false
}

func lineCol(s string, off int) (int, int) {
	if off > len(s) {
		off = len(s)
	}
	line := 1 + strings.Count(s[:off], "\n")
	start := strings.LastIndexByte(s[:off], '\n') + 1
	return line, off - start + 1
}

func offsetOf(s string, line, col int) (int, bool) {
	if line < 1 || col < 1 {
		return 0, false
	}
	off := 0
	for l := 1; l < line; l++ {
		i := strings.IndexByte(s[off:], '\n')
		if i < 0 {
			return 0, false
		}
		off += i + 1
	}
	end := strings.IndexByte(s[off:], '\n')
	if end < 0 {
		end = len(s) - off
	}
	if col-1 > end {
		return 0, false
	}
	return off + col - 1, true
}

// SourceHash identifies the .gox source a compiled module was built from.
func SourceHash(doc *Document) string {
	sum := sha256.Sum256([]byte(doc.Source))
	return hex.EncodeToString(sum[:])
}

// CompiledJSHeader is the first line of a compiled `script: ts` page; the
// runtime refuses JavaScript built from a different .gox source.
func CompiledJSHeader(doc *Document) string {
	return "// garmi:gox-sha256=" + SourceHash(doc) + "\n"
}

// TSDeclarations declares the "garmi" module that .ts templates import. The
// TypeScript compiler sees it as dist/ts/garmi.d.ts (ADR 0008).
//
//go:embed tsruntime.d.ts
var TSDeclarations string
