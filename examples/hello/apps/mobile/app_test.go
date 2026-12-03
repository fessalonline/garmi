package mobile

import (
	"net/http/httptest"
	"strings"
	"testing"

	gmobile "github.com/fessalonline/garmi/pkg/mobile"
)

func TestHandler(t *testing.T) {
	h, err := New(gmobile.Unavailable(gmobile.Desktop, "test"), false)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/_garmi/capabilities", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"camera":false`) {
		t.Fatalf("GET /_garmi/capabilities = %d %s", rec.Code, rec.Body)
	}
}
