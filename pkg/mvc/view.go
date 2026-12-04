// Package mvc serves .gox pages and views. It loads them from a file system
// and compiles them once at startup.
//
// Pages (pages/) are file-routed: Register adds one GET route per page
// (pages/users/[id].gox -> /users/:id). Views (views/) are never routed: a
// controller renders one with Views.Render, passing the variables that the
// view's ViewSet declares with their Go types (see ADR 0005).
package mvc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/fessalonline/garmi/pkg/gox"
)

// Page is a compiled page with its route.
type Page struct {
	// File is the page path relative to the pages directory, e.g. "users/[id].gox".
	File     string
	Route    string
	Doc      *gox.Document
	Template gox.Template
}

// Options configures Load.
type Options struct {
	// PagesDir and LayoutsDir are directories inside the file system.
	// Defaults: "pages" and "layouts".
	PagesDir, LayoutsDir string
	// Globals declares template variables and functions (see gox.HTMLOptions).
	Globals map[string]any
	// Platform keeps only pages that declare it (default "web").
	Platform gox.Platform
	// Layout, when set, replaces the layout of every page that declares one
	// (mobile builds use their mobile layout, e.g. "mobile").
	Layout string
	// CompiledTS holds the JavaScript the ssr-build executor compiles
	// (dist/ssr/ts): `script: ts` pages at "<page path>.js" relative to the
	// pages directory, and .ts templates at their own path with .js, listed
	// in its manifest.json. A TS page, view or layout without it (or with a
	// stale one) is served as an error and listed in Views.Warnings.
	CompiledTS fs.FS
	// Reload re-reads pages, layouts and CompiledTS when they change (at most
	// every 200ms) and serves new pages without a restart. For development
	// (`garmi run serve`); production compiles once.
	Reload bool
	// Islands holds the compiled WASM islands (the wasm-build executor's
	// dist/wasm), served at IslandsPrefix.
	Islands fs.FS
	// ViewsDir is the directory of controller-rendered views (default
	// "views"); it may be missing. Views are loaded for the web platform
	// only.
	ViewsDir string
	// ViewSets declare, per views subdirectory, the variables its views use
	// and their types. `garmi g wire` generates ViewSets() from every feature's
	// exported `var Views = mvc.ViewSet{...}`.
	ViewSets []ViewSet
	// ViewData supplies base variables for every view (for example the
	// layout's title), before the controller's own variables. Optional.
	ViewData DataFunc
	// OnlyViewSets compiles only the views inside the declared ViewSets
	// (none when there are none). Tests use it: each feature's test declares
	// its own ViewSet, and an app's page test declares none, because other
	// features' views need their own declarations.
	OnlyViewSets bool
}

// ViewSet declares the variables of the views in one directory of ViewsDir,
// using the same rules as Options.Globals: a variable is a nil pointer to
// its type, e.g. "product": (*Product)(nil).
type ViewSet struct {
	// Dir is the directory below ViewsDir, e.g. "products" for
	// views/products/*.gox.
	Dir string
	// Vars maps variable names to their declarations.
	Vars map[string]any
}

// Views is a set of compiled pages and views.
type Views struct {
	Pages []*Page
	// Views maps a view name, its path below ViewsDir without ".gox"
	// (e.g. "products/show"), to the compiled view. Route is empty.
	Views map[string]*Page
	// Warnings lists pages that cannot be served, e.g. `script: ts` pages
	// without compiled JavaScript.
	Warnings []string

	fsys fs.FS
	opts Options
	// rl serves the latest reload in development (Options.Reload).
	rl *reloader
}

// Load parses, type checks and compiles every page and view in fsys: pages
// with opts.Globals, and views with opts.Globals plus the Vars of their
// ViewSet. A template that uses an undeclared variable, field or function
// is an error here, at startup.
func Load(fsys fs.FS, opts Options) (*Views, error) {
	v, err := load(fsys, opts)
	if err != nil {
		return nil, err
	}
	if v.opts.Reload {
		v.rl = &reloader{views: v}
		v.rl.fingerprint, _ = fingerprint(v.fsys, v.opts)
	}
	return v, nil
}

func load(fsys fs.FS, opts Options) (*Views, error) {
	if opts.PagesDir == "" {
		opts.PagesDir = "pages"
	}
	if opts.LayoutsDir == "" {
		opts.LayoutsDir = "layouts"
	}
	if opts.ViewsDir == "" {
		opts.ViewsDir = "views"
	}
	if opts.Platform == "" {
		opts.Platform = gox.PlatformWeb
	}
	v := &Views{fsys: fsys, opts: opts}
	l := &loader{v: v, ts: gox.NewTSEngine(opts.CompiledTS), notCompiled: map[*gox.Document]error{}, tsLayouts: map[string]gox.Layout{}}
	layouts, err := l.parseDir(opts.LayoutsDir, true)
	if err != nil {
		return nil, err
	}
	l.layouts = map[string]*gox.Document{}
	goxLayouts := map[string]*gox.Document{}
	for _, rel := range sortedKeys(layouts) {
		d := layouts[rel]
		name := gox.TSTemplateName(rel)
		if prev, dup := l.layouts[name]; dup {
			return nil, fmt.Errorf("mvc: layout %q is both %s and %s", name, prev.Name, d.Name)
		}
		l.layouts[name] = d
		if !gox.IsTSTemplate(d.Name) {
			goxLayouts[name] = d
		}
	}
	l.goxLayouts = goxLayouts
	pages, err := l.parseDir(opts.PagesDir, false)
	if err != nil {
		return nil, err
	}
	for rel, d := range pages {
		d.ApplyDefaultLayout(rel, l.hasLayout)
	}
	if opts.Layout != "" {
		if !l.hasLayout(opts.Layout) {
			return nil, fmt.Errorf("mvc: layout %q not found in %s", opts.Layout, opts.LayoutsDir)
		}
		for _, d := range pages {
			if d.Frontmatter.Layout != "" {
				d.Frontmatter.Layout = opts.Layout
			}
		}
	}
	engine := gox.NewHTML(gox.HTMLOptions{Layouts: goxLayouts, Globals: withIslands(opts.Globals)})
	seen := map[string]string{}
	for _, rel := range sortedKeys(pages) {
		d := pages[rel]
		if !hasPlatform(d.Frontmatter.Platforms, opts.Platform) {
			continue
		}
		route := RouteFor(rel)
		if prev, dup := seen[route]; dup {
			return nil, fmt.Errorf("mvc: %s and %s both map to route %s", prev, rel, route)
		}
		seen[route] = rel
		t, err := l.compile(d, engine, opts.Globals)
		if err != nil {
			return nil, err
		}
		v.Pages = append(v.Pages, &Page{File: rel, Route: route, Doc: d, Template: t})
	}
	if err := l.loadViews(); err != nil {
		return nil, err
	}
	return v, nil
}

// loader compiles the pages, views and layouts of one Load.
type loader struct {
	v  *Views
	ts *gox.TSEngine
	// layouts maps a layout name to its .gox or .ts document; goxLayouts
	// holds the .gox ones, which the html/template engine composes itself.
	layouts, goxLayouts map[string]*gox.Document
	// notCompiled records .ts templates whose compiled JavaScript is
	// missing or stale.
	notCompiled map[*gox.Document]error
	tsLayouts   map[string]gox.Layout
}

func (l *loader) hasLayout(name string) bool { _, ok := l.layouts[name]; return ok }

// compile compiles a page or view with its layout. engine compiles .gox
// documents and .gox layouts; .ts templates and .ts layouts run on goja
// and are composed with gox.WithLayout. decls are the variables the
// template declares: when TypeScript renders, missing ones get their zero
// value, as the html/template engine gives them.
func (l *loader) compile(d *gox.Document, engine *gox.HTML, decls map[string]any) (gox.Template, error) {
	t, ts, err := l.compileLayout(d, engine)
	if err != nil || !ts {
		return t, err
	}
	return withDefaults{t: t, decls: decls}, nil
}

// compileLayout compiles d with its layout; ts reports whether TypeScript
// renders any part of it.
func (l *loader) compileLayout(d *gox.Document, engine *gox.HTML) (_ gox.Template, ts bool, _ error) {
	t, err := l.compileParts(d, engine)
	if err != nil {
		return nil, false, err
	}
	if gox.IsTSTemplate(d.Name) {
		return t, true, nil
	}
	ld := l.layouts[d.Frontmatter.Layout]
	return t, ld != nil && gox.IsTSTemplate(ld.Name), nil
}

func (l *loader) compileParts(d *gox.Document, engine *gox.HTML) (gox.Template, error) {
	if err := l.notCompiled[d]; err != nil {
		return l.warn(err), nil
	}
	name := d.Frontmatter.Layout
	var layout *gox.Document
	if name != "" {
		ld, ok := l.layouts[name]
		if !ok {
			return nil, &gox.Error{File: d.Name, Line: 1, Msg: fmt.Sprintf("unknown layout %q", name)}
		}
		layout = ld
	}
	tsLayout := layout != nil && gox.IsTSTemplate(layout.Name)
	var (
		t   gox.Template
		err error
	)
	switch {
	case gox.IsTSTemplate(d.Name):
		t, err = l.ts.Compile(d)
	default:
		doc := d
		if tsLayout {
			// The html/template engine knows only .gox layouts; the .ts layout wraps the result.
			c := *d
			c.Frontmatter.Layout = ""
			doc = &c
		}
		if d.Frontmatter.Script == gox.ScriptTS {
			t, err = gox.NewGoja(gox.GojaOptions{Layouts: engine, CompiledJS: l.compiledJS}).Compile(doc)
			if errors.Is(err, gox.ErrTSNotCompiled) {
				return l.warn(err), nil
			}
		} else {
			t, err = engine.Compile(doc)
		}
		if err != nil || !tsLayout {
			return t, err
		}
	}
	if err != nil || layout == nil {
		return t, err
	}
	if !tsLayout {
		lt, err := engine.CompileLayout(layout)
		if err != nil {
			return nil, err
		}
		return gox.WithLayout(t, gox.HTMLLayout(lt)), nil
	}
	if err := l.notCompiled[layout]; err != nil {
		return l.warn(fmt.Errorf("%s: layout %w", d.Name, err)), nil
	}
	lt, ok := l.tsLayouts[name]
	if !ok {
		c, err := l.ts.Compile(layout)
		if err != nil {
			return nil, err
		}
		lt = c
		l.tsLayouts[name] = lt
	}
	return gox.WithLayout(t, lt), nil
}

// withDefaults fills the variables a template declares but the request
// does not supply: a declaration (*T)(nil) gives T's zero value, and a
// constant gives itself. Functions are left to the template engine.
type withDefaults struct {
	t     gox.Template
	decls map[string]any
}

func (w withDefaults) Render(ctx context.Context, out io.Writer, vars map[string]any) error {
	all := make(map[string]any, len(w.decls)+len(vars))
	for k, decl := range w.decls {
		if decl == nil {
			continue
		}
		rt := reflect.TypeOf(decl)
		switch {
		case rt.Kind() == reflect.Pointer && reflect.ValueOf(decl).IsNil():
			all[k] = reflect.Zero(rt.Elem()).Interface()
		case rt.Kind() != reflect.Func:
			all[k] = decl
		}
	}
	for k, val := range vars {
		all[k] = val
	}
	return w.t.Render(ctx, out, all)
}

// compiledJS reads the JavaScript of a `script: ts` page.
func (l *loader) compiledJS(d *gox.Document) ([]byte, error) {
	if l.v.opts.CompiledTS == nil {
		return nil, fs.ErrNotExist
	}
	return fs.ReadFile(l.v.opts.CompiledTS, strings.TrimPrefix(d.Name, l.v.opts.PagesDir+"/")+".js")
}

// warn records a template that cannot render until it is compiled.
func (l *loader) warn(err error) gox.Template {
	l.v.Warnings = append(l.v.Warnings, err.Error())
	return errTemplate{err}
}

// loadViews compiles ViewsDir. Each view gets the app Globals plus the Vars
// of the ViewSet whose Dir contains it.
func (l *loader) loadViews() error {
	v := l.v
	v.Views = map[string]*Page{}
	if v.opts.Platform != gox.PlatformWeb {
		return nil // views are web-only; mobile builds share pages/, not views/
	}
	docs, err := l.parseDir(v.opts.ViewsDir, true)
	if err != nil {
		return err
	}
	sets := map[string]ViewSet{}
	for _, vs := range v.opts.ViewSets {
		dir := strings.Trim(vs.Dir, "/")
		if dir == "" {
			return errors.New("mvc: a ViewSet has an empty Dir")
		}
		if _, dup := sets[dir]; dup {
			return fmt.Errorf("mvc: two ViewSets declare %s/%s", v.opts.ViewsDir, dir)
		}
		if fi, err := fs.Stat(v.fsys, path.Join(v.opts.ViewsDir, dir)); err != nil || !fi.IsDir() {
			return fmt.Errorf("mvc: ViewSet %q: directory %s/%s not found", dir, v.opts.ViewsDir, dir)
		}
		for name := range vs.Vars {
			if _, clash := v.opts.Globals[name]; clash || name == IslandVar {
				return fmt.Errorf("mvc: ViewSet %q: variable %q is already a global", dir, name)
			}
		}
		sets[dir] = vs
	}
	engines := map[string]*gox.HTML{}
	engineFor := func(dir string) *gox.HTML {
		if e, ok := engines[dir]; ok {
			return e
		}
		globals := withIslands(v.opts.Globals)
		for k, decl := range sets[dir].Vars {
			globals[k] = decl
		}
		e := gox.NewHTML(gox.HTMLOptions{Layouts: l.goxLayouts, Globals: globals})
		engines[dir] = e
		return e
	}
	seen := map[string]string{}
	for _, rel := range sortedKeys(docs) {
		d := docs[rel]
		if !gox.IsTSTemplate(rel) && d.Frontmatter.Script == gox.ScriptTS {
			return fmt.Errorf("mvc: view %s: `script: ts` is supported for pages only; write a .ts view instead", rel)
		}
		d.ApplyDefaultLayout(rel, l.hasLayout)
		dir := ""
		for sd := range sets {
			if strings.HasPrefix(rel, sd+"/") && len(sd) > len(dir) {
				dir = sd
			}
		}
		if dir == "" && v.opts.OnlyViewSets {
			continue
		}
		name := gox.TSTemplateName(rel)
		if prev, dup := seen[name]; dup {
			return fmt.Errorf("mvc: view %q is both %s and %s", name, prev, rel)
		}
		seen[name] = rel
		decls := map[string]any{}
		for k, val := range v.opts.Globals {
			decls[k] = val
		}
		for k, val := range sets[dir].Vars {
			decls[k] = val
		}
		t, err := l.compile(d, engineFor(dir), decls)
		if err != nil {
			return err
		}
		v.Views[name] = &Page{File: rel, Doc: d, Template: t}
	}
	return nil
}

// errTemplate is a page that cannot render; Render returns its error.
type errTemplate struct{ err error }

func (t errTemplate) Render(context.Context, io.Writer, map[string]any) error { return t.err }

func hasPlatform(ps []gox.Platform, p gox.Platform) bool {
	for _, x := range ps {
		if x == p {
			return true
		}
	}
	return false
}

// parseDir parses the .gox files and loads the .ts templates of dir, keyed
// by their path relative to dir. A .ts template that is not compiled is
// recorded in l.notCompiled.
func (l *loader) parseDir(dir string, optional bool) (map[string]*gox.Document, error) {
	out := map[string]*gox.Document{}
	err := fs.WalkDir(l.v.fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		isTS := gox.IsTSTemplate(p)
		if path.Ext(p) != ".gox" && !isTS {
			return nil
		}
		src, err := fs.ReadFile(l.v.fsys, p)
		if err != nil {
			return err
		}
		var doc *gox.Document
		if isTS {
			doc, err = l.ts.Parse(p, src)
			if errors.Is(err, gox.ErrTSNotCompiled) {
				l.notCompiled[doc], err = err, nil
			}
		} else {
			doc, err = gox.Parse(p, src)
		}
		if err != nil {
			return err
		}
		out[strings.TrimPrefix(p, dir+"/")] = doc
		return nil
	})
	if err != nil && optional && isNotExist(err) {
		return out, nil
	}
	return out, err
}

func isNotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}

var dynamicSeg = regexp.MustCompile(`^\[([A-Za-z_][A-Za-z0-9_]*)\]$`)

// RouteFor maps a page path relative to the pages directory to its route:
// "index.gox" -> "/", "users/index.gox" -> "/users",
// "users/[id].gox" or "users/[id].ts" -> "/users/:id".
func RouteFor(rel string) string {
	rel = gox.TSTemplateName(rel)
	segs := strings.Split(rel, "/")
	if segs[len(segs)-1] == "index" {
		segs = segs[:len(segs)-1]
	}
	for i, s := range segs {
		if m := dynamicSeg.FindStringSubmatch(s); m != nil {
			segs[i] = ":" + m[1]
		}
	}
	return "/" + strings.Join(segs, "/")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
