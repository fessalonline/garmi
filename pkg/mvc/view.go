// Package mvc serves .gox pages: it loads pages and layouts from a file
// system, compiles them once at startup, and registers one GET route per page
// using file-system routing (pages/users/[id].gox -> /users/:id).
package mvc

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/mfessal/garmi/pkg/gox"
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
}

// Views is a set of compiled pages.
type Views struct {
	Pages []*Page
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
	engine := gox.NewScriggo(gox.ScriggoOptions{Layouts: byName, Globals: opts.Globals})
	v := &Views{}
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
		t, err := engine.Compile(d)
		if err != nil {
			return nil, err
		}
		v.Pages = append(v.Pages, &Page{File: rel, Route: route, Doc: d, Template: t})
	}
	return v, nil
}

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
	return err != nil && (strings.Contains(err.Error(), "file does not exist") || err == fs.ErrNotExist)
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
