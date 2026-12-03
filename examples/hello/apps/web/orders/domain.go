package orders

import (
	"context"
	"errors"
)

// Order is the orders view model, as the api app's JSON API
// returns it.
type Order struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ErrNotFound is returned when a order does not exist.
var ErrNotFound = errors.New("orders: not found")

// ErrInvalidName is returned when the api rejects a name.
var ErrInvalidName = errors.New("orders: name must not be empty")

// Store is the port the controller uses. The api app owns the data;
// Client is the HTTP adapter that implements Store.
type Store interface {
	List(ctx context.Context) ([]Order, error)
	Get(ctx context.Context, id int64) (Order, error)
	Create(ctx context.Context, name string) (Order, error)
	Update(ctx context.Context, id int64, name string) (Order, error)
	Delete(ctx context.Context, id int64) error
}
