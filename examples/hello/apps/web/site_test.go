package web

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/pkg/mvc"
	"github.com/fessalonline/garmi/pkg/routing"
)

func TestPagesRender(t *testing.T) {
	// Views are rendered by controllers; each feature's tests check its own.
	views, err := mvc.Load(Files, mvc.Options{Globals: Globals, OnlyViewSets: true})
	if err != nil {
		t.Fatal(err)
	}
	r := routing.New()
	if err := views.Register(r, Data); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	body, _ := io.ReadAll(rec.Result().Body)
	if rec.Code != 200 || !strings.Contains(string(body), "One Go codebase") {
		t.Fatalf("GET / = %d %q", rec.Code, body)
	}
}
