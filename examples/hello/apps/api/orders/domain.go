package orders

import (
	"context"
	"errors"

	"github.com/fessalonline/garmi/pkg/uow"
)

// Order is the orders aggregate.
type Order struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ErrNotFound is returned when a order does not exist.
var ErrNotFound = errors.New("orders: not found")

// ErrInvalidName is returned when a name is empty.
var ErrInvalidName = errors.New("orders: name must not be empty")

// Repository is the persistence port for Order. Adapters (sqlc by
// default) implement it; the transaction arrives as an explicit session.
type Repository interface {
	List(ctx context.Context, s uow.Session) ([]Order, error)
	Get(ctx context.Context, s uow.Session, id int64) (Order, error)
	Create(ctx context.Context, s uow.Session, name string) (Order, error)
	Update(ctx context.Context, s uow.Session, id int64, name string) (Order, error)
	Delete(ctx context.Context, s uow.Session, id int64) error
}
