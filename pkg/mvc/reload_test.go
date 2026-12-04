package mvc

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"

	"github.com/fessalonline/garmi/pkg/routing"
)

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	b, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(b)
}

func TestMatchRoute(t *testing.T) {
	p, ok := matchRoute("/users/:id", "/users/42")
	assert.True(t, ok)
	assert.Equal(t, map[string]string{"id": "42"}, p)
	_, ok = matchRoute("/users/:id", "/users")
	assert.False(t, ok)
	_, ok = matchRoute("/", "/")
	assert.True(t, ok)
	_, ok = matchRoute("/", "/x")
	assert.False(t, ok)
}

func TestReloadServesEditsAndNewPages(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, s string) {
		p := filepath.Join(dir, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(s), 0o644))
		later := time.Now().Add(time.Duration(len(s)) * time.Second) // distinct mtimes
		require.NoError(t, os.Chtimes(p, later, later))
	}
	write("pages/index.gox", "<p>v1</p>")
	write("pages/users/[id].gox", "<p>user {{ .id }}</p>")
	views, err := Load(os.DirFS(dir), Options{Reload: true, Globals: map[string]any{"id": (*string)(nil)}})
	require.NoError(t, err)
	r := routing.New()
	require.NoError(t, views.Register(r, func(req *http.Request, _ *Page) (map[string]any, error) {
		return map[string]any{"id": req.PathValue("id")}, nil
	}))

	code, body := get(t, r, "/")
	assert.Equal(t, 200, code)
	assert.Equal(t, "<p>v1</p>", body)
	_, body = get(t, r, "/users/7")
	assert.Equal(t, "<p>user 7</p>", body)
	code, _ = get(t, r, "/missing")
	assert.Equal(t, 404, code)

	write("pages/index.gox", "<p>version 2</p>")
	write("pages/about.gox", "<p>about</p>")
	time.Sleep(250 * time.Millisecond)
	_, body = get(t, r, "/")
	assert.Equal(t, "<p>version 2</p>", body)
	code, body = get(t, r, "/about")
	assert.Equal(t, 200, code)
	assert.Equal(t, "<p>about</p>", body)
}

func TestTSPageWithoutCompiledJS(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "pages"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pages", "stats.gox"), []byte("---\nscript: ts\n---\n<p>{{ props.n }}</p>"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pages", "index.gox"), []byte("<p>ok</p>"), 0o644))
	views, err := Load(os.DirFS(dir), Options{})
	require.NoError(t, err, "a TS page without JavaScript does not stop the app")
	require.Len(t, views.Warnings, 1)
	assert.Contains(t, views.Warnings[0], "garmi run ssr")
	r := routing.New()
	require.NoError(t, views.Register(r, nil))
	code, _ := get(t, r, "/")
	assert.Equal(t, 200, code)
	code, body := get(t, r, "/stats")
	assert.Equal(t, 500, code)
	assert.Contains(t, body, "internal server error")
}

func TestReloadServesEditedViews(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, s string, age int) {
		p := filepath.Join(dir, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(s), 0o644))
		at := time.Now().Add(time.Duration(age) * time.Second)
		require.NoError(t, os.Chtimes(p, at, at))
	}
	write("pages/index.gox", "<p>home</p>", 0)
	write("views/items/show.gox", "<p>v1 {{ .item }}</p>", 0)
	views, err := Load(os.DirFS(dir), Options{Reload: true, ViewSets: []ViewSet{{Dir: "items", Vars: map[string]any{"item": (*string)(nil)}}}})
	require.NoError(t, err)
	render := func() string {
		rec := httptest.NewRecorder()
		require.NoError(t, views.Render(rec, httptest.NewRequest("GET", "/", nil), "items/show", 200, map[string]any{"item": "a"}))
		return rec.Body.String()
	}
	assert.Equal(t, "<p>v1 a</p>", render())
	write("views/items/show.gox", "<p>v2 {{ .item }}</p>", 5)
	views.rl.checked = time.Time{} // skip the 200ms throttle
	assert.Equal(t, "<p>v2 a</p>", render())
}
