package gox

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"reflect"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"github.com/open2b/scriggo/native"
)

// .ts templates (ADR 0008): pages, views and layouts written as TypeScript
// modules. `garmi run ssr` compiles them with the native TypeScript 7.1
// compiler into a tree of CommonJS modules (dist/ssr/ts) with a manifest of
// source hashes; TSEngine runs them on goja.

// TSManifestFile is the manifest at the root of the compiled tree.
const TSManifestFile = "manifest.json"

// TSManifest records the SHA-256 (TSHash) of the source of every compiled
// .ts template, keyed by its project-relative path ("pages/index.ts").
type TSManifest struct {
	Compiler string            `json:"compiler"`
	Sources  map[string]string `json:"sources"`
}

// TSHash is the hash a TSManifest records for a source file.
func TSHash(src []byte) string {
	sum := sha256.Sum256(src)
	return hex.EncodeToString(sum[:])
}

// IsTSTemplate reports whether name is a .ts template: a .ts file that is
// neither a declaration file nor generated (props.gen.ts).
func IsTSTemplate(name string) bool {
	return strings.HasSuffix(name, ".ts") && !strings.HasSuffix(name, ".d.ts") && !strings.HasSuffix(name, ".gen.ts")
}

// TSTemplateName strips the extension of a template file name.
func TSTemplateName(name string) string {
	return strings.TrimSuffix(strings.TrimSuffix(name, ".ts"), ".gox")
}

//go:embed tsruntime.js
var tsRuntime string

var tsRuntimeProgram = goja.MustCompile("garmi", "(function(exports){"+tsRuntime+"\nreturn exports;})", true)

// TSEngine loads compiled .ts templates from compiled (dist/ssr/ts).
type TSEngine struct {
	compiled fs.FS
	manifest *TSManifest
	manErr   error

	mu    sync.Mutex
	progs map[string]*goja.Program
}

// NewTSEngine returns an engine over the compiled tree; compiled may be nil
// when nothing was compiled.
func NewTSEngine(compiled fs.FS) *TSEngine {
	e := &TSEngine{compiled: compiled, progs: map[string]*goja.Program{}}
	if compiled == nil {
		e.manErr = errors.New("no compiled TypeScript directory")
		return e
	}
	b, err := fs.ReadFile(compiled, TSManifestFile)
	if err != nil {
		e.manErr = err
		return e
	}
	var m TSManifest
	if err := json.Unmarshal(b, &m); err != nil {
		e.manErr = fmt.Errorf("%s: %w", TSManifestFile, err)
		return e
	}
	e.manifest = &m
	return e
}

// Parse loads the compiled module of the .ts template name (its path in the
// app's file system, e.g. "pages/index.ts") whose source is src, and
// returns its document: the source and the frontmatter from its `page`
// export. A missing or stale compile returns ErrTSNotCompiled with a
// document that has the default frontmatter.
func (e *TSEngine) Parse(name string, src []byte) (*Document, error) {
	doc := &Document{Name: name, Source: string(src), Frontmatter: DefaultFrontmatter()}
	doc.Frontmatter.Script = ScriptTS
	if e.manErr != nil {
		return doc, fmt.Errorf("%s: %w (%v)", name, ErrTSNotCompiled, e.manErr)
	}
	switch h, ok := e.manifest.Sources[name]; {
	case !ok:
		return doc, fmt.Errorf("%s: %w (not in %s)", name, ErrTSNotCompiled, TSManifestFile)
	case h != TSHash(src):
		return doc, fmt.Errorf("%s: %w (the compiled JavaScript is stale: the file changed after it was built)", name, ErrTSNotCompiled)
	}
	vm, err := e.newVM(name)
	if err != nil {
		return doc, err
	}
	if opts := vm.exports.Get("page"); opts != nil && !goja.IsUndefined(opts) {
		b, err := json.Marshal(opts.Export())
		if err != nil {
			return doc, fmt.Errorf("gox: %s: page options: %w", name, err)
		}
		fm, err := FrontmatterFromJSON(name, b)
		if err != nil {
			return doc, err
		}
		doc.Frontmatter = fm
	}
	return doc, nil
}

// FrontmatterFromJSON decodes the page options of a .ts template, the
// `export const page = {…}` object, with the keys and checks of .gox
// frontmatter. script and engine are not options of a .ts template.
func FrontmatterFromJSON(file string, b []byte) (Frontmatter, error) {
	fm := DefaultFrontmatter()
	keys := map[string]bool{}
	if err := decodeFrontmatter(file, b, &fm, keys); err != nil {
		var ge *Error
		if errors.As(err, &ge) {
			return fm, fmt.Errorf("%s: export const page: %s", file, ge.Msg)
		}
		return fm, err
	}
	for _, k := range []string{"script", "engine"} {
		if keys[k] {
			return fm, fmt.Errorf("%s: export const page: %q is not an option of a .ts template", file, k)
		}
	}
	fm.Script = ScriptTS
	return fm, nil
}

// Layout wraps rendered content: a .ts layout, or a .gox layout compiled
// with Scriggo.CompileLayout (see ScriggoLayout).
type Layout interface {
	RenderLayout(ctx context.Context, w io.Writer, vars map[string]any, content string) error
}

// ScriggoLayout adapts a layout compiled with Scriggo.CompileLayout.
func ScriggoLayout(t Template) Layout { return scriggoLayout{t} }

type scriggoLayout struct{ t Template }

func (l scriggoLayout) RenderLayout(ctx context.Context, w io.Writer, vars map[string]any, content string) error {
	lvars := make(map[string]any, len(vars)+1)
	for k, v := range vars {
		lvars[k] = v
	}
	html := native.HTML(content)
	lvars[ContentVar] = func() native.HTML { return html }
	return l.t.Render(ctx, w, lvars)
}

// WithLayout renders page into a buffer and then layout around it.
func WithLayout(page Template, layout Layout) Template {
	return layoutWrap{page: page, layout: layout}
}

type layoutWrap struct {
	page   Template
	layout Layout
}

func (t layoutWrap) Render(ctx context.Context, w io.Writer, vars map[string]any) error {
	var buf bytes.Buffer
	if err := t.page.Render(ctx, &buf, vars); err != nil {
		return err
	}
	return t.layout.RenderLayout(ctx, w, vars, buf.String())
}

// Compile returns the template of a .ts page, view or layout loaded with
// Parse. The default export renders it: render(props) for a page or view,
// layout(props, content) for a layout. Props are the template variables,
// passed as JSON (encoding/json, then JSON.parse), so their TypeScript
// types follow encoding/json; function values (such as the island helper)
// are left out.
func (e *TSEngine) Compile(doc *Document) (*TSTemplate, error) {
	t := &TSTemplate{engine: e, name: doc.Name}
	vm, err := e.newVM(doc.Name)
	if err != nil {
		return nil, err
	}
	t.pool.Put(vm)
	return t, nil
}

// TSTemplate is a compiled .ts template. It is a Template (page or view)
// and a Layout.
type TSTemplate struct {
	engine *TSEngine
	name   string
	pool   sync.Pool
}

// Render implements Template.
func (t *TSTemplate) Render(ctx context.Context, w io.Writer, vars map[string]any) error {
	return t.render(ctx, w, vars, nil)
}

// RenderLayout implements Layout.
func (t *TSTemplate) RenderLayout(ctx context.Context, w io.Writer, vars map[string]any, content string) error {
	return t.render(ctx, w, vars, &content)
}

func (t *TSTemplate) render(ctx context.Context, w io.Writer, vars map[string]any, content *string) error {
	props, err := tsProps(vars)
	if err != nil {
		return fmt.Errorf("gox: rendering %s: %w", t.name, err)
	}
	vm, _ := t.pool.Get().(*tsVM)
	if vm == nil {
		if vm, err = t.engine.newVM(t.name); err != nil {
			return err
		}
	}
	defer t.pool.Put(vm)
	stop := context.AfterFunc(ctx, func() { vm.rt.Interrupt(ctx.Err()) })
	defer stop()
	defer vm.rt.ClearInterrupt()

	fn, ok := goja.AssertFunction(vm.exports.Get("default"))
	if !ok {
		return fmt.Errorf("gox: %s does not export a default render function", t.name)
	}
	p, err := vm.parse(goja.Undefined(), vm.rt.ToValue(string(props)))
	if err != nil {
		return fmt.Errorf("gox: rendering %s: %w", t.name, err)
	}
	args := []goja.Value{p}
	what := "the default export of " + t.name
	if content != nil {
		c, err := vm.raw(goja.Undefined(), vm.rt.ToValue(*content))
		if err != nil {
			return err
		}
		args = append(args, c)
	}
	res, err := fn(goja.Undefined(), args...)
	if err != nil {
		return fmt.Errorf("gox: rendering %s: %w", t.name, err)
	}
	html, err := vm.unwrap(goja.Undefined(), res, vm.rt.ToValue(what))
	if err != nil {
		return fmt.Errorf("gox: rendering %s: %w", t.name, err)
	}
	_, err = io.WriteString(w, html.String())
	return err
}

// tsProps encodes template variables as a JSON object, leaving out
// function and channel values.
func tsProps(vars map[string]any) ([]byte, error) {
	m := make(map[string]any, len(vars))
	for k, v := range vars {
		if v != nil {
			switch reflect.TypeOf(v).Kind() {
			case reflect.Func, reflect.Chan:
				continue
			}
		}
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("template variables must encode as JSON: %w", err)
	}
	return b, nil
}

// tsVM is one goja runtime with the template module and its imports loaded.
type tsVM struct {
	rt                 *goja.Runtime
	exports            *goja.Object
	parse, raw, unwrap goja.Callable
}

// newVM loads the module compiled from the template name (its .js file)
// into a fresh runtime, with a require that resolves "garmi" and relative
// imports inside the compiled tree.
func (e *TSEngine) newVM(name string) (*tsVM, error) {
	rt := goja.New()
	garmi, err := runModule(rt, tsRuntimeProgram, nil)
	if err != nil {
		return nil, fmt.Errorf("gox: loading the garmi runtime: %w", err)
	}
	cache := map[string]*goja.Object{}
	var load func(file string) (*goja.Object, error)
	load = func(file string) (*goja.Object, error) {
		if m, ok := cache[file]; ok {
			return m, nil
		}
		prog, err := e.program(file)
		if err != nil {
			return nil, err
		}
		exports := rt.NewObject()
		cache[file] = exports // cycles see the partial exports, as in Node.js
		require := func(call goja.FunctionCall) goja.Value {
			spec := call.Argument(0).String()
			if spec == "garmi" {
				return garmi
			}
			if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
				panic(rt.NewGoError(fmt.Errorf("%s: cannot import %q: .ts templates import only \"garmi\" and relative paths", jsSource(file), spec)))
			}
			target := path.Join(path.Dir(file), spec)
			if !strings.HasSuffix(target, ".js") {
				target += ".js"
			}
			m, err := load(target)
			if err != nil {
				panic(rt.NewGoError(err))
			}
			return m
		}
		if _, err := runModule(rt, prog, []any{exports, require}); err != nil {
			delete(cache, file)
			return nil, fmt.Errorf("gox: %s: loading module: %w", jsSource(file), err)
		}
		return exports, nil
	}
	exports, err := load(TSTemplateName(name) + ".js")
	if err != nil {
		return nil, err
	}
	vm := &tsVM{rt: rt, exports: exports}
	var ok bool
	if vm.parse, ok = goja.AssertFunction(rt.Get("JSON").ToObject(rt).Get("parse")); !ok {
		return nil, errors.New("gox: JSON.parse is missing")
	}
	vm.raw, _ = goja.AssertFunction(garmi.Get("raw"))
	vm.unwrap, _ = goja.AssertFunction(garmi.Get("__unwrap"))
	return vm, nil
}

// program compiles a module of the compiled tree once; programs are shared
// by all runtimes.
func (e *TSEngine) program(file string) (*goja.Program, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p, ok := e.progs[file]; ok {
		return p, nil
	}
	if e.compiled == nil || !fs.ValidPath(file) {
		return nil, fmt.Errorf("%s: %w", jsSource(file), ErrTSNotCompiled)
	}
	src, err := fs.ReadFile(e.compiled, file)
	if err != nil {
		return nil, fmt.Errorf("%s: %w (%v)", jsSource(file), ErrTSNotCompiled, err)
	}
	p, err := goja.Compile(file, "(function(exports, require){"+string(src)+"\nreturn exports;})", true)
	if err != nil {
		return nil, fmt.Errorf("gox: %s: compiled JavaScript does not load: %w", file, err)
	}
	e.progs[file] = p
	return p, nil
}

// runModule runs a module wrapper program and calls it with args (exports
// first; a fresh object when args is nil).
func runModule(rt *goja.Runtime, prog *goja.Program, args []any) (*goja.Object, error) {
	v, err := rt.RunProgram(prog)
	if err != nil {
		return nil, err
	}
	factory, ok := goja.AssertFunction(v)
	if !ok {
		return nil, errors.New("module is not a function")
	}
	if args == nil {
		args = []any{rt.NewObject()}
	}
	vals := make([]goja.Value, len(args))
	for i, a := range args {
		vals[i] = rt.ToValue(a)
	}
	res, err := factory(goja.Undefined(), vals...)
	if err != nil {
		return nil, err
	}
	return res.ToObject(rt), nil
}

// jsSource names the .ts file a compiled module comes from.
func jsSource(file string) string { return strings.TrimSuffix(file, ".js") + ".ts" }
