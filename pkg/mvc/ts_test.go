package mvc

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"

	"github.com/fessalonline/garmi/pkg/gox"
	"github.com/fessalonline/garmi/pkg/routing"
)

// tsApp is an app with .ts and .gox pages, views and layouts, and the
// CommonJS modules `garmi run ssr` would compile for its .ts files.
func tsApp(t *testing.T, extra fstest.MapFS) (fstest.MapFS, fstest.MapFS) {
	t.Helper()
	app := fstest.MapFS{
		"layouts/main.gox":            {Data: []byte("<html>{{ Content() }}</html>")},
		"layouts/plain.ts":            {Data: []byte("plain layout source")},
		"pages/index.ts":              {Data: []byte("index source")},
		"pages/wrapped.gox":           {Data: []byte("---\nlayout: plain\n---\n<p>{{ title }}</p>")},
		"pages/bare.ts":               {Data: []byte("bare source")},
		"views/products/show.ts":      {Data: []byte("show source")},
		"views/products/list.ts":      {Data: []byte("list source")},
		"views/products/props.gen.ts": {Data: []byte("// generated types, not a template")},
	}
	for k, v := range extra {
		app[k] = v
	}
	js := map[string]string{
		"layouts/plain.js":       `var g = require("garmi"); exports.default = function (p, c) { return g.html` + "`<div title=\"${p.title}\">${c}</div>`" + `; };`,
		"pages/index.js":         `var g = require("garmi"); exports.default = function (p) { return g.html` + "`<h1>${p.title}</h1>`" + `; };`,
		"pages/bare.js":          `var g = require("garmi"); exports.page = { layout: "plain" }; exports.default = function () { return g.html` + "`<p>bare</p>`" + `; };`,
		"views/products/list.js": `var g = require("garmi"); exports.page = { layout: "none" }; exports.default = function (p) { return g.html` + "`${String(p.products)}|${p.product.name === \"\"}|${p.version}|${typeof p.island}`" + `; };`,
		"views/products/show.js": `var g = require("garmi"); exports.default = function (p) { return g.html` + "`<b>${p.product.name}</b>`" + `; };`,
	}
	compiled := fstest.MapFS{}
	man := gox.TSManifest{Sources: map[string]string{}}
	for name, code := range js {
		compiled[name] = &fstest.MapFile{Data: []byte(code)}
		src := strings.TrimSuffix(name, ".js") + ".ts"
		if f, ok := app[src]; ok {
			man.Sources[src] = gox.TSHash(f.Data)
		}
	}
	b, err := json.Marshal(man)
	require.NoError(t, err)
	compiled[gox.TSManifestFile] = &fstest.MapFile{Data: b}
	return app, compiled
}

type tsProduct struct {
	Name string `json:"name"`
}

func TestTSTemplates(t *testing.T) {
	app, compiled := tsApp(t, nil)
	v, err := Load(app, Options{
		Globals:    map[string]any{"title": (*string)(nil), "version": "1.0"},
		CompiledTS: compiled,
		ViewSets:   []ViewSet{{Dir: "products", Vars: map[string]any{"product": (*tsProduct)(nil), "products": (*[]tsProduct)(nil)}}},
		ViewData: func(*http.Request, *Page) (map[string]any, error) {
			return map[string]any{"title": "T&C"}, nil
		},
	})
	require.NoError(t, err)
	assert.Empty(t, v.Warnings)

	r := routing.New()
	require.NoError(t, v.Register(r, func(*http.Request, *Page) (map[string]any, error) {
		return map[string]any{"title": "<Hi>"}, nil
	}))
	for target, want := range map[string]string{
		"/":        "<html><h1>&lt;Hi&gt;</h1></html>",                // .ts page, .gox layout (default main)
		"/wrapped": `<div title="&lt;Hi&gt;"><p>&lt;Hi&gt;</p></div>`, // .gox page, .ts layout
		"/bare":    `<div title="&lt;Hi&gt;"><p>bare</p></div>`,       // .ts page, .ts layout
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
		body, _ := io.ReadAll(rec.Result().Body)
		assert.Equal(t, http.StatusOK, rec.Code, target)
		assert.Equal(t, want, string(body), target)
	}

	rec := httptest.NewRecorder()
	require.NoError(t, v.Render(rec, httptest.NewRequest("GET", "/", nil), "products/show", 200, map[string]any{"product": tsProduct{"<Lamp>"}}))
	assert.Equal(t, `<html><b>&lt;Lamp&gt;</b></html>`, rec.Body.String(), ".ts view with the default .gox layout")
	assert.NotContains(t, v.Views, "products/props.gen")

	// Declared variables the controller leaves out get their zero value, and
	// constants their value, as in Scriggo; functions are left out.
	rec = httptest.NewRecorder()
	require.NoError(t, v.Render(rec, httptest.NewRequest("GET", "/", nil), "products/list", 200, nil))
	assert.Equal(t, `null|true|1.0|undefined`, rec.Body.String())
}

func TestTSTemplateErrors(t *testing.T) {
	tests := []struct {
		name  string
		extra fstest.MapFS
		err   string
	}{
		{"route served twice", fstest.MapFS{"pages/index.gox": {Data: []byte("x")}}, "both map to route /"},
		{"layout in both languages", fstest.MapFS{"layouts/plain.gox": {Data: []byte("{{ Content() }}")}}, `layout "plain" is both`},
		{"view in both languages", fstest.MapFS{"views/products/show.gox": {Data: []byte("x")}}, `view "products/show" is both`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app, compiled := tsApp(t, tc.extra)
			_, err := Load(app, Options{Globals: map[string]any{"title": (*string)(nil)}, CompiledTS: compiled,
				ViewSets: []ViewSet{{Dir: "products", Vars: map[string]any{"product": (*tsProduct)(nil)}}}})
			assert.ErrorContains(t, err, tc.err)
		})
	}
}

func TestTSTemplatesNotCompiled(t *testing.T) {
	app, compiled := tsApp(t, nil)
	app["pages/index.ts"] = &fstest.MapFile{Data: []byte("edited since the build")}
	v, err := Load(app, Options{Globals: map[string]any{"title": (*string)(nil)}, CompiledTS: compiled,
		ViewSets: []ViewSet{{Dir: "products", Vars: map[string]any{"product": (*tsProduct)(nil)}}}})
	require.NoError(t, err)
	require.Len(t, v.Warnings, 1)
	assert.Contains(t, v.Warnings[0], "pages/index.ts")
	assert.Contains(t, v.Warnings[0], "stale")

	// Without any compiled tree, every .ts template and the .gox page in a
	// .ts layout are reported.
	v, err = Load(app, Options{Globals: map[string]any{"title": (*string)(nil)},
		ViewSets: []ViewSet{{Dir: "products", Vars: map[string]any{"product": (*tsProduct)(nil)}}}})
	require.NoError(t, err)
	assert.Len(t, v.Warnings, 5)
}

func TestRouteForTS(t *testing.T) {
	assert.Equal(t, "/users/:id", RouteFor("users/[id].ts"))
	assert.Equal(t, "/", RouteFor("index.ts"))
}
