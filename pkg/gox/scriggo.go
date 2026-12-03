package gox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/open2b/scriggo"
	"github.com/open2b/scriggo/ast"
	"github.com/open2b/scriggo/native"
)

// ScriggoOptions configures the Scriggo engine.
type ScriggoOptions struct {
	// Layouts maps layout names (as used in the `layout` frontmatter field) to
	// parsed layout documents. A layout places the page with {{ Content() }}.
	Layouts map[string]*Document
	// Globals declares names visible to every template, using Scriggo's rules:
	// a variable is a pointer to its type, e.g. "title": (*string)(nil), and
	// its value is supplied per render in Template.Render's vars; a function is
	// the function value; a constant is its value.
	Globals map[string]any
}

// Scriggo is the default .gox engine. Templates are compiled once (at
// startup) and rendered with contextual autoescaping.
type Scriggo struct {
	opts ScriggoOptions
}

// NewScriggo returns a Scriggo engine.
func NewScriggo(opts ScriggoOptions) *Scriggo { return &Scriggo{opts: opts} }

// Name implements Engine.
func (*Scriggo) Name() EngineName { return EngineScriggo }

const (
	scriggoPage      = "page.html"
	scriggoLayoutDir = "layouts/"
)

// Compile implements Engine.
func (e *Scriggo) Compile(doc *Document) (Template, error) {
	files, sources, err := e.files(doc)
	if err != nil {
		return nil, err
	}
	var opts *scriggo.BuildOptions
	if len(e.opts.Globals) > 0 {
		globals := make(native.Declarations, len(e.opts.Globals))
		for k, v := range e.opts.Globals {
			globals[k] = v
		}
		opts = &scriggo.BuildOptions{Globals: globals}
	}
	t, err := scriggo.BuildTemplate(files, scriggoPage, opts)
	if err != nil {
		return nil, mapScriggoError(err, sources)
	}
	return &scriggoTemplate{t: t, name: doc.Name}, nil
}

// errChecked stops a Scriggo build after parsing and expansion.
var errChecked = errors.New("gox: check complete")

// Check parses doc and its layout with Scriggo's parser and resolves
// extends/macros, stopping before type checking. Type checking needs the
// globals the application declares, so it happens in Compile at startup;
// Check is what the ssr-build executor runs at build time.
func (e *Scriggo) Check(doc *Document) error {
	files, sources, err := e.files(doc)
	if err != nil {
		return err
	}
	_, err = scriggo.BuildTemplate(files, scriggoPage, &scriggo.BuildOptions{
		ExpandedTransformer: func(*ast.Tree) error { return errChecked },
	})
	if err == nil || errors.Is(err, errChecked) {
		return nil
	}
	return mapScriggoError(err, sources)
}

func (e *Scriggo) files(doc *Document) (scriggo.Files, map[string]source, error) {
	if err := checkEngine(doc, EngineScriggo); err != nil {
		return nil, nil, err
	}
	files := scriggo.Files{}
	sources := map[string]source{}

	page := doc.TemplateSource()
	prefix := ""
	if name := doc.Frontmatter.Layout; name != "" {
		layout, ok := e.opts.Layouts[name]
		if !ok {
			return nil, nil, &Error{File: doc.Name, Line: 1, Msg: fmt.Sprintf("unknown layout %q", name)}
		}
		if layout.Frontmatter.Layout != "" {
			return nil, nil, &Error{File: layout.Name, Line: 1, Msg: "nested layouts are not supported: a layout cannot declare a layout"}
		}
		if layout.Frontmatter.Script == ScriptTS {
			return nil, nil, fmt.Errorf("%s: %w", layout.Name, ErrScriptMismatch)
		}
		lpath := scriggoLayoutDir + name + ".html"
		files[lpath] = []byte(layout.TemplateSource())
		sources[lpath] = source{doc: layout}
		// Keep the wrapper on the first line so page line numbers are unchanged.
		prefix = fmt.Sprintf(`{%% extends "/%s" %%}{%% macro Content %%}`, lpath)
		page = prefix + page + "{% end macro %}"
	}
	files[scriggoPage] = []byte(page)
	sources[scriggoPage] = source{doc: doc, firstLineShift: len(prefix)}
	return files, sources, nil
}

type source struct {
	doc            *Document
	firstLineShift int
}

func mapScriggoError(err error, sources map[string]source) error {
	var be *scriggo.BuildError
	if !errors.As(err, &be) {
		return err
	}
	src, ok := sources[strings.TrimPrefix(be.Path(), "/")]
	if !ok {
		return err
	}
	pos := be.Position()
	col := pos.Column
	if pos.Line == 1 {
		col -= src.firstLineShift
		if col < 1 {
			col = 1
		}
	}
	return &Error{
		File: src.doc.Name,
		Line: src.doc.BodyLine + pos.Line - 1,
		Col:  col,
		Msg:  be.Message(),
		Err:  err,
	}
}

type scriggoTemplate struct {
	t    *scriggo.Template
	name string
}

// Render implements Template. Invalid vars (wrong type, undeclared) are
// reported as errors instead of panics.
func (t *scriggoTemplate) Render(ctx context.Context, w io.Writer, vars map[string]any) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("gox: rendering %s: %v", t.name, p)
		}
	}()
	if err := t.t.Run(w, vars, &scriggo.RunOptions{Context: ctx}); err != nil {
		return fmt.Errorf("gox: rendering %s: %w", t.name, err)
	}
	return nil
}

// ContentVar is the variable a layout compiled with CompileLayout calls to
// place the page: {{ Content() }}. Its value is supplied per render.
const ContentVar = "Content"

// CompileLayout compiles a layout on its own, for pages that are not
// rendered by Scriggo (`script: ts` pages). The page HTML is supplied per
// render as vars[ContentVar], a func() native.HTML.
func (e *Scriggo) CompileLayout(layout *Document) (Template, error) {
	if err := checkEngine(layout, EngineScriggo); err != nil {
		return nil, err
	}
	globals := native.Declarations{ContentVar: (*func() native.HTML)(nil)}
	for k, v := range e.opts.Globals {
		globals[k] = v
	}
	files := scriggo.Files{scriggoPage: []byte(layout.TemplateSource())}
	t, err := scriggo.BuildTemplate(files, scriggoPage, &scriggo.BuildOptions{Globals: globals})
	if err != nil {
		return nil, mapScriggoError(err, map[string]source{scriggoPage: {doc: layout}})
	}
	return &scriggoTemplate{t: t, name: layout.Name}, nil
}
