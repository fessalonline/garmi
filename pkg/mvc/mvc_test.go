package mvc

import (
	"context"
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

func TestRouteFor(t *testing.T) {
	for in, want := range map[string]string{
		"index.gox":         "/",
		"about.gox":         "/about",
		"users/index.gox":   "/users",
		"users/[id].gox":    "/users/:id",
		"a/[x]/b/[y_2].gox": "/a/:x/b/:y_2",
	} {
		assert.Equal(t, want, RouteFor(in), in)
	}
}

func TestLoadRegisterAndRender(t *testing.T) {
	fsys := fstest.MapFS{
		"layouts/main.gox":     {Data: []byte("<html><title>{{ title }}</title>{{ Content() }}</html>")},
		"pages/index.gox":      {Data: []byte("---\nlayout: main\n---\n<h1>{{ title }}</h1>")},
		"pages/users/[id].gox": {Data: []byte("<p>user {{ id }}</p>")},
		"pages/app.gox":        {Data: []byte("---\nplatforms: [ios]\n---\nmobile only")},
	}
	v, err := Load(fsys, Options{Globals: map[string]any{"title": (*string)(nil), "id": (*string)(nil)}})
	require.NoError(t, err)
	require.Len(t, v.Pages, 2, "ios-only page is excluded from web")

	r := routing.New()
	require.NoError(t, v.Register(r, func(req *http.Request, p *Page) (map[string]any, error) {
		return map[string]any{"title": "Home & co", "id": routing.Param(req, "id")}, nil
	}))
	for target, want := range map[string]string{
		"/":         "<html><title>Home &amp; co</title><h1>Home &amp; co</h1></html>",
		"/users/42": "<html><title>Home &amp; co</title><p>user 42</p></html>", // no layout key: main by default
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
		body, _ := io.ReadAll(rec.Result().Body)
		assert.Equal(t, http.StatusOK, rec.Code, target)
		assert.Equal(t, want, string(body), target)
		assert.Equal(t, "text/html; charset=utf-8", rec.Header().Get("Content-Type"))
	}
}

func TestLoadErrors(t *testing.T) {
	_, err := Load(fstest.MapFS{"pages/a.gox": {Data: []byte("{{ nope }}")}}, Options{})
	assert.ErrorContains(t, err, "undefined: nope")
	_, err = Load(fstest.MapFS{
		"pages/a/index.gox": {Data: []byte("x")},
		"pages/a.gox":       {Data: []byte("y")},
	}, Options{})
	assert.ErrorContains(t, err, "both map to route /a")
}

func TestPlatformAndLayoutOverride(t *testing.T) {
	fsys := fstest.MapFS{
		"layouts/main.gox":   {Data: []byte("<web>{{ Content() }}</web>")},
		"layouts/mobile.gox": {Data: []byte("<mobile>{{ Content() }}</mobile>")},
		"pages/index.gox":    {Data: []byte("---\nlayout: main\nplatforms: [web, ios, android]\n---\nhome")},
		"pages/admin.gox":    {Data: []byte("---\nlayout: main\n---\nadmin")},
	}
	v, err := Load(fsys, Options{Platform: "android", Layout: "mobile"})
	require.NoError(t, err)
	require.Len(t, v.Pages, 1, "web-only page excluded")
	var b strings.Builder
	require.NoError(t, v.Pages[0].Template.Render(context.Background(), &b, nil))
	assert.Equal(t, "<mobile>home</mobile>", b.String())
	_, err = Load(fsys, Options{Platform: "ios", Layout: "tablet"})
	assert.ErrorContains(t, err, `layout "tablet" not found`)
}

type product struct {
	ID   int64
	Name string
}

func viewFS() fstest.MapFS {
	return fstest.MapFS{
		"layouts/main.gox":        {Data: []byte("<title>{{ title }}</title><main>{{ Content() }}</main>")},
		"pages/index.gox":         {Data: []byte("<p>home</p>")},
		"views/products/show.gox": {Data: []byte("---\nlayout: main\n---\n<h1>{{ product.Name }}</h1>")},
		"views/products/list.gox": {Data: []byte("{% for _, p := range products %}<li>{{ p.ID }}</li>{% end %}")},
		"views/plain.gox":         {Data: []byte("---\nlayout: none\n---\n<p>plain {{ title }}</p>")},
	}
}

var productViews = ViewSet{Dir: "products", Vars: map[string]any{
	"product":  (*product)(nil),
	"products": (*[]product)(nil),
}}

func TestRenderViews(t *testing.T) {
	views, err := Load(viewFS(), Options{
		Globals:  map[string]any{"title": (*string)(nil)},
		ViewSets: []ViewSet{productViews},
		ViewData: func(*http.Request, *Page) (map[string]any, error) {
			return map[string]any{"title": "Shop"}, nil
		},
	})
	require.NoError(t, err)
	assert.Len(t, views.Pages, 1, "views are not routed")

	tests := []struct {
		name, view string
		status     int
		vars       map[string]any
		wantCode   int
		wantBody   string
	}{
		{"typed view model with layout", "products/show", 200, map[string]any{"product": product{1, "Lamp"}}, 200, "<title>Shop</title><main><h1>Lamp</h1></main>"},
		{"slice, default layout", "products/list", 200, map[string]any{"products": []product{{1, "a"}, {2, "b"}}}, 200, "<title>Shop</title><main><li>1</li><li>2</li></main>"},
		{"status is kept", "products/show", http.StatusUnprocessableEntity, map[string]any{"product": product{2, "x"}}, 422, "<title>Shop</title><main><h1>x</h1></main>"},
		{"controller vars override ViewData, layout: none", "plain", 200, map[string]any{"title": "Own"}, 200, "<p>plain Own</p>"},
		{"unknown view", "products/missing", 200, nil, 500, "internal server error\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			err := views.Render(rec, httptest.NewRequest("GET", "/", nil), tc.view, tc.status, tc.vars)
			assert.Equal(t, tc.wantCode, rec.Code)
			assert.Equal(t, tc.wantBody, rec.Body.String())
			assert.Equal(t, tc.wantCode == 500, err != nil)
		})
	}
}

func TestViewLoadErrors(t *testing.T) {
	tests := []struct {
		name string
		opts Options
		want string
	}{
		{"undeclared variable", Options{Globals: map[string]any{"title": (*string)(nil)}}, "product"},
		{"missing view set dir", Options{Globals: map[string]any{"title": (*string)(nil)}, ViewSets: []ViewSet{productViews, {Dir: "orders"}}}, `directory views/orders not found`},
		{"var shadows a global", Options{Globals: map[string]any{"title": (*string)(nil), "product": (*string)(nil)}, ViewSets: []ViewSet{productViews}}, `"product" is already a global`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(viewFS(), tc.opts)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

func TestRedirect(t *testing.T) {
	rec := httptest.NewRecorder()
	Redirect(rec, httptest.NewRequest("POST", "/products", nil), "/products/1")
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, "/products/1", rec.Header().Get("Location"))
}

func TestViewsAreWebOnly(t *testing.T) {
	views, err := Load(viewFS(), Options{Platform: gox.PlatformIOS, Globals: map[string]any{"title": (*string)(nil)}})
	require.NoError(t, err, "views with undeclared variables are not compiled for mobile")
	assert.Empty(t, views.Views)
}

func TestOnlyViewSets(t *testing.T) {
	g := map[string]any{"title": (*string)(nil)}
	views, err := Load(viewFS(), Options{OnlyViewSets: true, Globals: g})
	require.NoError(t, err)
	assert.Empty(t, views.Views, "no view sets: pages only")
	assert.Len(t, views.Pages, 1)

	views, err = Load(viewFS(), Options{OnlyViewSets: true, Globals: g, ViewSets: []ViewSet{productViews}})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"products/show", "products/list"}, keys(views.Views), "views/plain.gox is outside every set")
}

func keys[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
