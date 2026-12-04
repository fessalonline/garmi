package executors

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestWasmBuildNeedsIslandsAndTinyGo(t *testing.T) {
	orig := LookPath
	t.Cleanup(func() { LookPath = orig })
	LookPath = func(string) (string, error) { return "", exec.ErrNotFound }

	_, err := WasmBuild{}.Prepare(context.Background(), task(t.TempDir(), nil))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "garmi g wasm-component <name> -p web")

	dir := writeFiles(t, map[string]string{"islands/counter/main.go": "package main\nfunc main() {}\n", "islands/not-ident/x.go": ""})
	names, err := Islands(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{"counter"}, names)
	_, err = WasmBuild{}.Prepare(context.Background(), task(dir, map[string]any{"islands": "chart"}))
	assert.ErrorContains(t, err, `island "chart" not found`)
	_, err = WasmBuild{}.Prepare(context.Background(), task(dir, nil))
	assert.ErrorIs(t, err, ErrTinyGoNotAvailable)
	assert.ErrorIs(t, BuildIslands(context.Background(), dir, names, "z", io.Discard), ErrTinyGoNotAvailable)
}

func TestAirConfig(t *testing.T) {
	c := airConfig("./cmd/web")
	assert.Contains(t, c, `cmd = "go build -o ./dist/dev/app`)
	assert.Contains(t, c, ` ./cmd/web"`)
	assert.Contains(t, c, `entrypoint = ["./dist/dev/app`)
	assert.Contains(t, c, `"pages", "layouts", "islands"`)
}

func TestDevProxyInjectsHMRAndStreamsEvents(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/data.json" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"a":1}`)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Length", "13")
		_, _ = io.WriteString(w, "<h1>home</h1>")
	}))
	defer app.Close()
	hub := newHMRHub()
	defer hub.close()
	proxy := httptest.NewServer(devProxy(strings.TrimPrefix(app.URL, "http://"), hub))
	defer proxy.Close()

	body := func(p string) (int, string) {
		res, err := http.Get(proxy.URL + p)
		require.NoError(t, err)
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	code, html := body("/")
	assert.Equal(t, 200, code)
	assert.Equal(t, "<h1>home</h1>"+HMRClient, html)
	_, js := body("/data.json")
	assert.Equal(t, `{"a":1}`, js)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, proxy.URL+HMRPath, nil)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()
	assert.Equal(t, "text/event-stream", res.Header.Get("Content-Type"))
	r := bufio.NewReader(res.Body)
	for line := ""; !strings.HasPrefix(line, ": connected"); {
		line, err = r.ReadString('\n')
		require.NoError(t, err)
	}
	hub.send("css")
	var got []string
	for len(got) < 2 {
		line, err := r.ReadString('\n')
		require.NoError(t, err)
		if line = strings.TrimSpace(line); line != "" {
			got = append(got, line)
		}
	}
	assert.Equal(t, []string{"event: css", "data: {}"}, got)

	app.Close()
	code, html = body("/")
	assert.Equal(t, http.StatusBadGateway, code)
	assert.Contains(t, html, "(re)starting")
	assert.Contains(t, html, HMRPath)
}
