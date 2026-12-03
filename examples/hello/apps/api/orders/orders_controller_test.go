package orders

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/pkg/routing"
)

func TestControllerJSON(t *testing.T) {
	r := routing.New()
	if err := RegisterOrdersControllerRoutes(r, NewOrdersController(NewService(newFakeRepo(), &fakeWork{}))); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		method, path, body string
		wantCode           int
		wantBody           string
	}{
		{"POST", "/orders", `{"name":"Ada"}`, 201, `{"id":1,"name":"Ada"}`},
		{"POST", "/orders", `{"name":" "}`, 422, "name must not be empty"},
		{"POST", "/orders", `not json`, 400, "invalid JSON body"},
		{"GET", "/orders", "", 200, `[{"id":1,"name":"Ada"}]`},
		{"GET", "/orders/1", "", 200, `{"id":1,"name":"Ada"}`},
		{"GET", "/orders/9", "", 404, "not found"},
		{"GET", "/orders/x", "", 400, "invalid id"},
		{"PUT", "/orders/1", `{"name":"Grace"}`, 200, `{"id":1,"name":"Grace"}`},
		{"DELETE", "/orders/1", "", 204, ""},
		{"DELETE", "/orders/1", "", 404, "not found"},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
			if rec.Code != tc.wantCode || !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("%s %s = %d %q, want %d containing %q", tc.method, tc.path, rec.Code, rec.Body.String(), tc.wantCode, tc.wantBody)
			}
		})
	}
}
