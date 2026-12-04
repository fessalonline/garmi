package routing

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func tagger(tag string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("X-Chain", tag)
			next.ServeHTTP(w, r)
		})
	}
}

func do(t *testing.T, h http.Handler, method, target string) *http.Response {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec.Result()
}

func TestRouterDispatchParamsAndMiddleware(t *testing.T) {
	r := New()
	r.Use(tagger("root"))
	require.NoError(t, r.HandleFunc("GET", "/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "home")
	}))
	api := r.Group("/api", tagger("api"))
	require.NoError(t, api.HandleFunc("get", "/users/:id", func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.WriteString(w, "user "+Param(req, "id"))
	}))

	res := do(t, r, "GET", "/api/users/42")
	body, _ := io.ReadAll(res.Body)
	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.Equal(t, "user 42", string(body))
	assert.Equal(t, []string{"root", "api"}, res.Header.Values("X-Chain"))

	res = do(t, r, "GET", "/")
	body, _ = io.ReadAll(res.Body)
	assert.Equal(t, "home", string(body))

	assert.Equal(t, http.StatusNotFound, do(t, r, "GET", "/nope").StatusCode)
	assert.Equal(t, http.StatusMethodNotAllowed, do(t, r, "POST", "/api/users/1").StatusCode)

	assert.Equal(t, []Route{{"GET", "/"}, {"GET", "/api/users/:id"}}, r.Routes())
}

func TestRouterRejectsBadRoutes(t *testing.T) {
	r := New()
	h := http.NotFoundHandler()
	assert.Error(t, r.Handle("FETCH", "/x", h))
	assert.ErrorIs(t, r.Handle("GET", "x", h), ErrInvalidPath)
	require.NoError(t, r.Handle("GET", "/u/:id", h))
	err := r.Handle("GET", "/u/:name", h)
	require.Error(t, err, "conflicting pattern must be an error, not a panic")
	assert.Contains(t, err.Error(), "GET /u/:name")
}
