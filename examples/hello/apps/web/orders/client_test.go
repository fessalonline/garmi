package orders

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClient(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /orders":
			_ = json.NewEncoder(w).Encode([]Order{{ID: 1, Name: "Ada"}})
		case "GET /orders/1":
			_ = json.NewEncoder(w).Encode(Order{ID: 1, Name: "Ada"})
		case "POST /orders":
			var in struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Name == "" {
				http.Error(w, "name must not be empty", http.StatusUnprocessableEntity)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(Order{ID: 2, Name: in.Name})
		case "DELETE /orders/1":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	c := NewClient(APIBase(api.URL))
	ctx := context.Background()

	tests := []struct {
		name    string
		run     func() error
		wantErr error
	}{
		{"list", func() error {
			rows, err := c.List(ctx)
			if err == nil && len(rows) != 1 {
				t.Errorf("rows = %v", rows)
			}
			return err
		}, nil},
		{"get", func() error {
			row, err := c.Get(ctx, 1)
			if err == nil && row.Name != "Ada" {
				t.Errorf("row = %v", row)
			}
			return err
		}, nil},
		{"get missing", func() error { _, err := c.Get(ctx, 9); return err }, ErrNotFound},
		{"create", func() error {
			row, err := c.Create(ctx, "Grace")
			if err == nil && row.ID != 2 {
				t.Errorf("row = %v", row)
			}
			return err
		}, nil},
		{"create invalid", func() error { _, err := c.Create(ctx, ""); return err }, ErrInvalidName},
		{"delete", func() error { return c.Delete(ctx, 1) }, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
