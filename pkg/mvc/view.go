// Package mvc serves .gox pages: it loads pages and layouts from a file
// system, compiles them once at startup, and registers one GET route per page
// using file-system routing (pages/users/[id].gox -> /users/:id).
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
}

// Views is a set of compiled pages.
type Views struct {
	Pages []*Page
	// Warnings lists pages that cannot be served, e.g. `script: ts` pages
	// without compiled JavaScript.
	Warnings []string

	fsys fs.FS
	opts Options
}

// Load parses and compiles every page in fsys. Scriggo pages are compiled
// with opts.Globals; quicktemplate/templ pages must be served through their
// generated code and are rejected here.
func Load(fsys fs.FS, opts Options) (*Views, error) {
	if opts.PagesDir == "" {
		opts.PagesDir = "pages"
	}
	if opts.LayoutsDir == "" {
		opts.LayoutsDir = "layouts"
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
	return v, nil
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
