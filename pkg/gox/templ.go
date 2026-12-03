package gox

import (
	"fmt"
	"strings"
)

// Templ transpiles .gox pages to templ (.templ) components. The ssr-build
// executor runs `templ generate` on the result.
//
// Each page becomes `templ <Name>(p <Name>Props)`; the <Name>Props type is
// written by the user in the same package.
type Templ struct {
	// Package is the Go package name written into generated files.
	Package string
}

// NewTempl returns the templ transpiler engine for package pkg.
func NewTempl(pkg string) *Templ { return &Templ{Package: pkg} }

// Name implements Engine.
func (*Templ) Name() EngineName { return EngineTempl }

// Compile transpiles doc and returns a *CodegenTemplate; rendering it returns
// ErrRequiresCodegen.
func (t *Templ) Compile(doc *Document) (Template, error) {
	src, err := t.Transpile(doc)
	if err != nil {
		return nil, err
	}
	name := ComponentName(doc.Name)
	return &CodegenTemplate{Engine: EngineTempl, FileName: strings.ToLower(name[:1]) + name[1:] + ".templ", FuncName: name, Source: src}, nil
}

// Transpile returns the .templ source for doc.
func (t *Templ) Transpile(doc *Document) ([]byte, error) {
	if err := checkCodegen(doc, EngineTempl); err != nil {
		return nil, err
	}
	if !isIdent(t.Package) {
		return nil, fmt.Errorf("gox: templ: invalid package name %q", t.Package)
	}
	e := &templEmitter{}
	if err := walk(doc, e); err != nil {
		return nil, err
	}
	name := ComponentName(doc.Name)
	var b strings.Builder
	fmt.Fprintf(&b, "// %s\n\npackage %s\n\n", generatedHeader(doc), t.Package)
	if e.usesFmt {
		b.WriteString("import \"fmt\"\n\n")
	}
	fmt.Fprintf(&b, "templ %s(p %sProps) {\n", name, name)
	b.WriteString(e.b.String())
	b.WriteString("}\n")
	return []byte(b.String()), nil
}

type templEmitter struct {
	b       strings.Builder
	usesFmt bool
}

func (e *templEmitter) text(s string) { e.b.WriteString(s) }

func (e *templEmitter) expr(x string) {
	e.usesFmt = true
	fmt.Fprintf(&e.b, "{ fmt.Sprint(%s) }", x)
}

// templ requires control flow on its own lines, so every statement is
// emitted between newlines.

func (e *templEmitter) open(k stmtKind, clause string) error {
	fmt.Fprintf(&e.b, "\n%s %s {\n", keyword(k), clause)
	return nil
}

func (e *templEmitter) branch(k stmtKind, clause string) error {
	switch k {
	case stmtElseIf:
		fmt.Fprintf(&e.b, "\n} else if %s {\n", clause)
	case stmtElse:
		e.b.WriteString("\n} else {\n")
	case stmtCase:
		fmt.Fprintf(&e.b, "\ncase %s:\n", clause)
	case stmtDefault:
		e.b.WriteString("\ndefault:\n")
	}
	return nil
}

func (e *templEmitter) close(stmtKind) error {
	e.b.WriteString("\n}\n")
	return nil
}

func (e *templEmitter) jump(k stmtKind) error {
	return fmt.Errorf("%w: `%s` cannot be expressed in templ markup", ErrUnsupported, keyword(k))
}

func (e *templEmitter) code(s string) error {
	fmt.Fprintf(&e.b, "\n{{ %s }}\n", s)
	return nil
}
