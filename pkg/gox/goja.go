package gox

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"github.com/open2b/scriggo/native"
)

// GojaOptions configures the TypeScript-mode runtime.
type GojaOptions struct {
	// CompiledJS returns the JavaScript compiled from a `script: ts` page by
	// the ssr-build executor (TypeScript 7.1 transpileModule, CommonJS). It
	// returns an error wrapping fs.ErrNotExist when there is none.
	CompiledJS func(doc *Document) ([]byte, error)
	// Layouts compiles the page's layout (a `script: go` Scriggo layout).
	Layouts *Scriggo
}

// Goja runs `script: ts` pages. It is opt-in and slower than the Go
// engines: every render executes JavaScript in a goja VM. Do not use it on
// performance-sensitive pages.
type Goja struct {
	opts GojaOptions
}

// NewGoja returns the TypeScript-mode runtime.
func NewGoja(opts GojaOptions) *Goja { return &Goja{opts: opts} }

// Name implements Engine. TypeScript pages keep `engine: scriggo` (their
// layout engine); the runtime is selected by `script: ts`.
func (*Goja) Name() EngineName { return EngineScriggo }

// Compile implements Engine.
func (g *Goja) Compile(doc *Document) (Template, error) {
	if doc.Frontmatter.Script != ScriptTS {
		return nil, fmt.Errorf("gox: %s is a `script: go` page; compile it with a Go engine", doc.Name)
	}
	if doc.Frontmatter.Engine != EngineScriggo {
		return nil, fmt.Errorf("%w: %s: `script: ts` pages use engine scriggo (for their layout), not %q", ErrEngineMismatch, doc.Name, doc.Frontmatter.Engine)
	}
	if g.opts.CompiledJS == nil {
		return nil, fmt.Errorf("%s: %w", doc.Name, ErrTSNotCompiled)
	}
	js, err := g.opts.CompiledJS(doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w (%v)", doc.Name, ErrTSNotCompiled, err)
	}
	if !bytes.HasPrefix(js, []byte(CompiledJSHeader(doc))) {
		return nil, fmt.Errorf("%s: %w (the compiled JavaScript is stale: the page changed after it was built)", doc.Name, ErrTSNotCompiled)
	}
	prog, err := goja.Compile(doc.Name+".js", "(function(exports){"+string(js)+"\nreturn exports;})", true)
	if err != nil {
		return nil, fmt.Errorf("gox: %s: compiled JavaScript does not load: %w", doc.Name, err)
	}
	t := &gojaTemplate{name: doc.Name, prog: prog}
	if name := doc.Frontmatter.Layout; name != "" {
		if g.opts.Layouts == nil {
			return nil, &Error{File: doc.Name, Line: 1, Msg: fmt.Sprintf("layout %q needs GojaOptions.Layouts", name)}
		}
		ldoc, ok := g.opts.Layouts.opts.Layouts[name]
		if !ok {
			return nil, &Error{File: doc.Name, Line: 1, Msg: fmt.Sprintf("unknown layout %q", name)}
		}
		if t.layout, err = g.opts.Layouts.CompileLayout(ldoc); err != nil {
			return nil, err
		}
	}
	// Load once now so that module-level errors surface at startup.
	vm, err := t.newVM()
	if err != nil {
		return nil, err
	}
	t.pool.Put(vm)
	return t, nil
}

type gojaVM struct {
	rt     *goja.Runtime
	render goja.Callable
}

type gojaTemplate struct {
	name   string
	prog   *goja.Program
	layout Template
	pool   sync.Pool
}

func (t *gojaTemplate) newVM() (*gojaVM, error) {
	rt := goja.New()
	rt.SetFieldNameMapper(goja.UncapFieldNameMapper())
	v, err := rt.RunProgram(t.prog)
	if err != nil {
		return nil, fmt.Errorf("gox: %s: %w", t.name, err)
	}
	factory, ok := goja.AssertFunction(v)
	if !ok {
		return nil, fmt.Errorf("gox: %s: compiled module is not a function", t.name)
	}
	exports, err := factory(goja.Undefined(), rt.NewObject())
	if err != nil {
		return nil, fmt.Errorf("gox: %s: loading module: %w", t.name, err)
	}
	render, ok := goja.AssertFunction(exports.ToObject(rt).Get("render"))
	if !ok {
		return nil, fmt.Errorf("gox: %s: compiled module does not export render", t.name)
	}
	return &gojaVM{rt: rt, render: render}, nil
}

// Render implements Template. Values in vars are exposed to the page as
// `props`; Go struct fields are visible with a lower-case first letter.
func (t *gojaTemplate) Render(ctx context.Context, w io.Writer, vars map[string]any) error {
	vm, _ := t.pool.Get().(*gojaVM)
	if vm == nil {
		var err error
		if vm, err = t.newVM(); err != nil {
			return err
		}
	}
	defer t.pool.Put(vm)
	stop := context.AfterFunc(ctx, func() { vm.rt.Interrupt(ctx.Err()) })
	defer stop()
	defer vm.rt.ClearInterrupt()

	var page strings.Builder
	out := vm.rt.NewObject()
	_ = out.Set("text", func(s string) { page.WriteString(s) })
	_ = out.Set("expr", func(v goja.Value) {
		if o, ok := v.(*goja.Object); ok {
			if r := o.Get("__goxRaw"); r != nil && !goja.IsUndefined(r) {
				page.WriteString(r.String())
				return
			}
		}
		if goja.IsUndefined(v) || goja.IsNull(v) {
			return
		}
		page.WriteString(html.EscapeString(v.String()))
	})
	props := map[string]any{}
	for k, v := range vars {
		props[k] = v
	}
	if _, err := vm.render(goja.Undefined(), vm.rt.ToValue(props), out); err != nil {
		return fmt.Errorf("gox: rendering %s: %w", t.name, err)
	}
	if t.layout == nil {
		_, err := io.WriteString(w, page.String())
		return err
	}
	lvars := make(map[string]any, len(vars)+1)
	for k, v := range vars {
		lvars[k] = v
	}
	content := native.HTML(page.String())
	lvars[ContentVar] = func() native.HTML { return content }
	return t.layout.Render(ctx, w, lvars)
}
