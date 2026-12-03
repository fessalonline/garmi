package orders

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/pkg/mvc"
	"github.com/fessalonline/garmi/pkg/routing"

	site "hello/apps/web"
)

// fakeStore is an in-memory Store.
type fakeStore struct {
	rows   map[int64]Order
	nextID int64
}

func (s *fakeStore) List(context.Context) ([]Order, error) {
	var out []Order
	for id := int64(1); id <= s.nextID; id++ {
		if row, ok := s.rows[id]; ok {
			out = append(out, row)
		}
	}
	return out, nil
}

func (s *fakeStore) Get(_ context.Context, id int64) (Order, error) {
	row, ok := s.rows[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	return row, nil
}

func (s *fakeStore) Create(_ context.Context, name string) (Order, error) {
	if strings.TrimSpace(name) == "" {
		return Order{}, ErrInvalidName
	}
	s.nextID++
	row := Order{ID: s.nextID, Name: strings.TrimSpace(name)}
	s.rows[row.ID] = row
	return row, nil
}

func (s *fakeStore) Update(_ context.Context, id int64, name string) (Order, error) {
	if strings.TrimSpace(name) == "" {
		return Order{}, ErrInvalidName
	}
	if _, ok := s.rows[id]; !ok {
		return Order{}, ErrNotFound
	}
	row := Order{ID: id, Name: strings.TrimSpace(name)}
	s.rows[id] = row
	return row, nil
}

func (s *fakeStore) Delete(_ context.Context, id int64) error {
	if _, ok := s.rows[id]; !ok {
		return ErrNotFound
	}
	delete(s.rows, id)
	return nil
}

// TestControllerPages renders the real views (../views/orders) with the
// app's globals, as the server does.
func TestControllerPages(t *testing.T) {
	views, err := mvc.Load(os.DirFS(".."), mvc.Options{Globals: site.Globals, ViewData: site.Data, ViewSets: []mvc.ViewSet{Views}, OnlyViewSets: true})
	if err != nil {
		t.Fatal(err)
	}
	store := &fakeStore{rows: map[int64]Order{}}
	r := routing.New()
	if err := RegisterOrdersControllerRoutes(r, NewOrdersController(store, views)); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		method, path, name string
		wantCode           int
		want               string // body substring, or Location for redirects
	}{
		{"GET", "/orders", "", 200, "No orders yet."},
		{"GET", "/orders/new", "", 200, `action="/orders"`},
		{"POST", "/orders", " ", 422, "Name must not be empty."},
		{"POST", "/orders", "<b>Lamp</b>", 303, "/orders/1"},
		{"GET", "/orders/1", "", 200, "&lt;b&gt;Lamp&lt;/b&gt;"},
		{"GET", "/orders/1/edit", "", 200, `action="/orders/1"`},
		{"POST", "/orders/1", "Desk", 303, "/orders/1"},
		{"POST", "/orders/1", "", 422, "Name must not be empty."},
		{"GET", "/orders", "", 200, `<a href="/orders/1">Desk</a>`},
		{"POST", "/orders/1/delete", "", 303, "/orders"},
		{"GET", "/orders/1", "", 404, ""},
		{"GET", "/orders/x", "", 404, ""},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			var req *http.Request
			if tc.method == "POST" {
				req = httptest.NewRequest("POST", tc.path, strings.NewReader(url.Values{"name": {tc.name}}.Encode()))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			} else {
				req = httptest.NewRequest(tc.method, tc.path, nil)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("%s %s = %d, want %d\n%s", tc.method, tc.path, rec.Code, tc.wantCode, rec.Body.String())
			}
			got := rec.Body.String()
			if rec.Code == http.StatusSeeOther {
				got = rec.Header().Get("Location")
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("%s %s: %q does not contain %q", tc.method, tc.path, got, tc.want)
			}
		})
	}
}
