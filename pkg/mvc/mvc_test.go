package mvc

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mfessal/garmi/pkg/routing"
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
		"/users/42": "<p>user 42</p>",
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
