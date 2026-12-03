package orders

import (
	"context"
	"errors"
	"sort"
	"testing"

	"github.com/fessalonline/garmi/pkg/uow"
)

// fakeRepo is an in-memory Repository.
type fakeRepo struct {
	rows   map[int64]Order
	nextID int64
}

func newFakeRepo() *fakeRepo { return &fakeRepo{rows: map[int64]Order{}} }

func (r *fakeRepo) List(_ context.Context, _ uow.Session) ([]Order, error) {
	out := make([]Order, 0, len(r.rows))
	for _, row := range r.rows {
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (r *fakeRepo) Get(_ context.Context, _ uow.Session, id int64) (Order, error) {
	row, ok := r.rows[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	return row, nil
}

func (r *fakeRepo) Create(_ context.Context, _ uow.Session, name string) (Order, error) {
	r.nextID++
	row := Order{ID: r.nextID, Name: name}
	r.rows[row.ID] = row
	return row, nil
}

func (r *fakeRepo) Update(_ context.Context, _ uow.Session, id int64, name string) (Order, error) {
	if _, ok := r.rows[id]; !ok {
		return Order{}, ErrNotFound
	}
	row := Order{ID: id, Name: name}
	r.rows[id] = row
	return row, nil
}

func (r *fakeRepo) Delete(_ context.Context, _ uow.Session, id int64) error {
	if _, ok := r.rows[id]; !ok {
		return ErrNotFound
	}
	delete(r.rows, id)
	return nil
}

// fakeWork runs fn without a database, counting units of work.
type fakeWork struct{ calls int }

func (w *fakeWork) Do(ctx context.Context, fn func(context.Context, uow.Session) error) error {
	w.calls++
	return fn(ctx, uow.Direct(nil))
}

func TestService(t *testing.T) {
	work := &fakeWork{}
	svc := NewService(newFakeRepo(), work)
	ctx := context.Background()

	created, err := svc.Create(ctx, "  Ada  ")
	if err != nil || created.Name != "Ada" {
		t.Fatalf("Create = %+v, %v", created, err)
	}
	tests := []struct {
		name    string
		run     func() error
		wantErr error
	}{
		{"get", func() error { _, err := svc.Get(ctx, created.ID); return err }, nil},
		{"get missing", func() error { _, err := svc.Get(ctx, 999); return err }, ErrNotFound},
		{"create empty", func() error { _, err := svc.Create(ctx, " "); return err }, ErrInvalidName},
		{"update", func() error { _, err := svc.Update(ctx, created.ID, "Grace"); return err }, nil},
		{"update empty", func() error { _, err := svc.Update(ctx, created.ID, ""); return err }, ErrInvalidName},
		{"update missing", func() error { _, err := svc.Update(ctx, 999, "x"); return err }, ErrNotFound},
		{"delete missing", func() error { return svc.Delete(ctx, 999) }, ErrNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Grace" {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if err := svc.Delete(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if work.calls == 0 {
		t.Fatal("use cases must run in a unit of work")
	}
}
