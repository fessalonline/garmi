package gox

import (
	"path"
	"strings"
)

// MainLayout is the layout a page falls back to when it names none.
const MainLayout = "main"

// DefaultLayout returns the layout for a page or view at rel (slash-separated,
// relative to its pages or views directory) that names none: the layout
// matching its folder, walking up ("admin/reports/q1.gox" tries
// "admin/reports", then "admin"), then MainLayout. has reports whether a
// layout exists. It returns "" when none of them does.
func DefaultLayout(rel string, has func(name string) bool) string {
	for dir := path.Dir(strings.TrimPrefix(rel, "/")); dir != "." && dir != "/" && dir != ""; dir = path.Dir(dir) {
		if has(dir) {
			return dir
		}
	}
	if has(MainLayout) {
		return MainLayout
	}
	return ""
}

// ApplyDefaultLayout sets the layout of a document that names none, unless
// it says "layout: none". Only scriggo pages (including "script: ts" pages)
// get a default: quicktemplate and templ layouts are composed by the
// ssr-build executor. Loaders call it before any layout override.
func (d *Document) ApplyDefaultLayout(rel string, has func(name string) bool) {
	fm := &d.Frontmatter
	if fm.Layout != "" || fm.NoLayout || fm.Engine != EngineScriggo {
		return
	}
	fm.Layout = DefaultLayout(rel, has)
}
