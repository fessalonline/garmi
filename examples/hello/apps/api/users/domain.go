package users

import (
	"context"
	"errors"

	"github.com/fessalonline/garmi/pkg/uow"
)

// User is the users aggregate.
type User struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ErrNotFound is returned when a user does not exist.
var ErrNotFound = errors.New("users: not found")

// Repository is the persistence port for User. Adapters (sqlc by
// default) implement it; the transaction arrives as an explicit session.
type Repository interface {
	Get(ctx context.Context, s uow.Session, id int64) (User, error)
	Create(ctx context.Context, s uow.Session, name string) (User, error)
}
