package mvc

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"

	"github.com/fessalonline/garmi/pkg/routing"
)

func TestIslands(t *testing.T) {
	fsys := fstest.MapFS{
		"pages/counter.gox": {Data: []byte("---\nwasm: counter\n---\n<h1>c</h1>{{ island \"counter\" .state }}{{ island \"counter\" 7 }}")},
		"pages/wrong.gox":   {Data: []byte("---\nwasm: counter\n---\n{{ island \"chart\" 1 }}")},
		"pages/none.gox":    {Data: []byte("{{ island \"counter\" 1 }}")},
	}
	islands := fstest.MapFS{"counter.wasm": {Data: []byte("\x00asm")}, "wasm_exec.js": {Data: []byte("// glue")}}
	state := map[string]any{"count": 3, "x": "</script>"}
	v, err := Load(fsys, Options{Islands: islands, Globals: map[string]any{"state": state}})
	require.NoError(t, err)
	r := routing.New()
	require.NoError(t, v.Register(r, nil))
	srv := httptest.NewServer(r)
	defer srv.Close()
	get := func(p string) (int, string, string) {
		res, err := http.Get(srv.URL + p)
		require.NoError(t, err)
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Type"), string(b)
	}

	code, _, body := get("/counter")
	require.Equal(t, 200, code, body)
	assert.Contains(t, body, `<garmi-island name="counter" id="counter-1"></garmi-island><script>(window.__INITIAL_STATE__=window.__INITIAL_STATE__||{})["counter-1"]={"count":3,"x":"\u003c/script\u003e"};</script>`)
	assert.Contains(t, body, `["counter-2"]=7;`)
	assert.Equal(t, 1, countOf(body, "wasm_exec.js"), "glue loaded once per response")
	assert.Contains(t, body, `fetch("/_garmi/islands/"+n+".wasm")`)

	code, _, _ = get("/wrong")
	assert.Equal(t, 500, code)
	code, _, _ = get("/none")
	assert.Equal(t, 500, code)

	code, ct, body := get("/_garmi/islands/counter.wasm")
	assert.Equal(t, 200, code)
	assert.Equal(t, "application/wasm", ct)
	assert.Equal(t, "\x00asm", body)
	code, _, _ = get("/_garmi/islands/missing.wasm")
	assert.Equal(t, 404, code)
}

func countOf(s, sub string) int { return strings.Count(s, sub) }
