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
	// Globals declares template variables and functions (see gox.ScriggoOptions).
	Globals map[string]any
	// Platform keeps only pages that declare it (default "web").
	Platform gox.Platform
	// Layout, when set, replaces the layout of every page that declares one
	// (mobile builds use their mobile layout, e.g. "mobile").
	Layout string
	// CompiledTS holds the JavaScript the ssr-build executor compiles from
	// `script: ts` pages (dist/ssr/ts), at "<page path>.js" relative to the
	// pages directory. A TS page without it is served as an error and listed
	// in Views.Warnings.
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

// Load parses and compiles every page and view in fsys. Scriggo pages are
// compiled with opts.Globals, and views with opts.Globals plus the Vars of
// their ViewSet; quicktemplate/templ pages must be served through their
// generated code and are rejected here.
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
	layouts, err := parseDir(fsys, opts.LayoutsDir, true)
	if err != nil {
		return nil, err
	}
	byName := map[string]*gox.Document{}
	for rel, d := range layouts {
		byName[strings.TrimSuffix(rel, ".gox")] = d
	}
	pages, err := parseDir(fsys, opts.PagesDir, false)
	if err != nil {
		return nil, err
	}
	hasLayout := func(name string) bool { _, ok := byName[name]; return ok }
	for rel, d := range pages {
		d.ApplyDefaultLayout(rel, hasLayout)
	}
	if opts.Layout != "" {
		if _, ok := byName[opts.Layout]; !ok {
			return nil, fmt.Errorf("mvc: layout %q not found in %s", opts.Layout, opts.LayoutsDir)
		}
		for _, d := range pages {
			if d.Frontmatter.Layout != "" {
				d.Frontmatter.Layout = opts.Layout
			}
		}
	}
	engine := gox.NewScriggo(gox.ScriggoOptions{Layouts: byName, Globals: withIslands(opts.Globals)})
	ts := gox.NewGoja(gox.GojaOptions{Layouts: engine, CompiledJS: func(d *gox.Document) ([]byte, error) {
		if opts.CompiledTS == nil {
			return nil, fs.ErrNotExist
		}
		return fs.ReadFile(opts.CompiledTS, strings.TrimPrefix(d.Name, opts.PagesDir+"/")+".js")
	}})
	v := &Views{fsys: fsys, opts: opts}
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
		var t gox.Template
		if d.Frontmatter.Script == gox.ScriptTS {
			t, err = ts.Compile(d)
			if errors.Is(err, gox.ErrTSNotCompiled) {
				v.Warnings = append(v.Warnings, err.Error())
				t, err = errTemplate{err}, nil
			}
		} else {
			t, err = engine.Compile(d)
		}
		if err != nil {
			return nil, err
		}
		v.Pages = append(v.Pages, &Page{File: rel, Route: route, Doc: d, Template: t})
	}
	if err := v.loadViews(byName); err != nil {
		return nil, err
	}
	return v, nil
}

// loadViews compiles ViewsDir. Each view gets the app Globals plus the Vars
// of the ViewSet whose Dir contains it.
func (v *Views) loadViews(layouts map[string]*gox.Document) error {
	v.Views = map[string]*Page{}
	if v.opts.Platform != gox.PlatformWeb {
		return nil // views are web-only; mobile builds share pages/, not views/
	}
	docs, err := parseDir(v.fsys, v.opts.ViewsDir, true)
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
	engines := map[string]*gox.Scriggo{}
	engineFor := func(dir string) *gox.Scriggo {
		if e, ok := engines[dir]; ok {
			return e
		}
		globals := withIslands(v.opts.Globals)
		for k, decl := range sets[dir].Vars {
			globals[k] = decl
		}
		e := gox.NewScriggo(gox.ScriggoOptions{Layouts: layouts, Globals: globals})
		engines[dir] = e
		return e
	}
	hasLayout := func(name string) bool { _, ok := layouts[name]; return ok }
	for _, rel := range sortedKeys(docs) {
		d := docs[rel]
		if d.Frontmatter.Script == gox.ScriptTS {
			return fmt.Errorf("mvc: view %s: `script: ts` is supported for pages only", rel)
		}
		d.ApplyDefaultLayout(rel, hasLayout)
		dir := ""
		for sd := range sets {
			if strings.HasPrefix(rel, sd+"/") && len(sd) > len(dir) {
				dir = sd
			}
		}
		if dir == "" && v.opts.OnlyViewSets {
			continue
		}
		t, err := engineFor(dir).Compile(d)
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(rel, ".gox")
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

func parseDir(fsys fs.FS, dir string, optional bool) (map[string]*gox.Document, error) {
	out := map[string]*gox.Document{}
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || path.Ext(p) != ".gox" {
			return nil
		}
		src, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		doc, err := gox.Parse(p, src)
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
// "users/[id].gox" -> "/users/:id".
func RouteFor(rel string) string {
	rel = strings.TrimSuffix(rel, ".gox")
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
