package users

import (
	"context"
	"errors"
	"testing"

	"github.com/fessalonline/garmi/pkg/uow"
)

// fakeRepo is an in-memory Repository.
type fakeRepo struct {
	rows   map[int64]User
	nextID int64
}

func (r *fakeRepo) Get(_ context.Context, _ uow.Session, id int64) (User, error) {
	row, ok := r.rows[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return row, nil
}

func (r *fakeRepo) Create(_ context.Context, _ uow.Session, name string) (User, error) {
	r.nextID++
	row := User{ID: r.nextID, Name: name}
	r.rows[row.ID] = row
	return row, nil
}

// fakeWork runs fn without a database, counting units of work.
type fakeWork struct{ calls int }

func (w *fakeWork) Do(ctx context.Context, fn func(context.Context, uow.Session) error) error {
	w.calls++
	return fn(ctx, uow.Direct(nil))
}

func TestServiceCreateAndGet(t *testing.T) {
	work := &fakeWork{}
	svc := NewService(&fakeRepo{rows: map[int64]User{}}, work)
	ctx := context.Background()

	created, err := svc.Create(ctx, "  Ada  ")
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "Ada" {
		t.Fatalf("name = %q", created.Name)
	}
	got, err := svc.Get(ctx, created.ID)
	if err != nil || got != created {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	if _, err := svc.Get(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: err = %v", err)
	}
	if _, err := svc.Create(ctx, " "); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("empty name: err = %v", err)
	}
	if work.calls != 3 {
		t.Fatalf("units of work = %d, want 3", work.calls)
	}
}
