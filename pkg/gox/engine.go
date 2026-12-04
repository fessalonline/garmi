package gox

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// Template is a compiled page.
type Template interface {
	// Render writes the page to w. vars supplies values for the variables the
	// engine declared (see ScriggoOptions.Vars).
	Render(ctx context.Context, w io.Writer, vars map[string]any) error
}

// Engine compiles parsed .gox documents.
type Engine interface {
	Name() EngineName
	Compile(doc *Document) (Template, error)
}

var (
	// ErrRequiresCodegen is returned when rendering a page whose engine
	// (quicktemplate, templ) generates Go code at build time.
	ErrRequiresCodegen = errors.New("gox: engine renders through generated Go code; run the ssr-build executor (`garmi run ssr`) and call the generated function")
	// ErrEngineMismatch is returned when a document is compiled by an engine
	// other than the one its frontmatter selects.
	ErrEngineMismatch = errors.New("gox: engine mismatch")
	// ErrScriptMismatch is returned when a `script: ts` page is given to a Go
	// template engine; TypeScript pages run on the goja runtime (NewGoja).
	ErrScriptMismatch = errors.New("gox: `script: ts` pages run on the goja runtime (gox.NewGoja), not on a Go template engine")
	// ErrTSNotCompiled is returned when a `script: ts` page has no compiled
	// JavaScript, or JavaScript built from a different version of the page.
	ErrTSNotCompiled = errors.New("gox: TypeScript template needs compiled JavaScript: run `garmi run ssr` (it compiles .ts templates and `script: ts` pages into dist/ssr/ts)")
	// ErrUnsupported is returned for template constructs an engine cannot express.
	ErrUnsupported = errors.New("gox: unsupported construct")
)

func checkEngine(doc *Document, want EngineName) error {
	if doc.Frontmatter.Engine != want {
		return fmt.Errorf("%w: %s selects engine %q, compiled with %q", ErrEngineMismatch, doc.Name, doc.Frontmatter.Engine, want)
	}
	if doc.Frontmatter.Script == ScriptTS {
		return fmt.Errorf("%s: %w", doc.Name, ErrScriptMismatch)
	}
	return nil
}

// CodegenTemplate holds the source generated for a code-generating engine.
// Rendering it at runtime is not possible; Render returns ErrRequiresCodegen.
type CodegenTemplate struct {
	Engine EngineName
	// FileName is the suggested output file name, e.g. "index.qtpl".
	FileName string
	// FuncName is the generated function or component name.
	FuncName string
	// Source is the generated .qtpl or .templ source.
	Source []byte
}

// Render always fails with ErrRequiresCodegen.
func (t *CodegenTemplate) Render(context.Context, io.Writer, map[string]any) error {
	return fmt.Errorf("%s (%s): %w", t.FileName, t.Engine, ErrRequiresCodegen)
}
