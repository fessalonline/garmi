package orders

import (
	"context"
	"database/sql"
	"errors"

	"github.com/fessalonline/garmi/pkg/uow"

	"hello/apps/api/orders/sqlcdb"
)

// sqlcRepository is the sqlc adapter for Repository. Queries run on the
// session's DBTX, so they join the caller's unit of work.
type sqlcRepository struct{}

// NewRepository returns the sqlc-backed Repository.
func NewRepository() Repository { return sqlcRepository{} }

func (sqlcRepository) List(ctx context.Context, s uow.Session) ([]Order, error) {
	rows, err := sqlcdb.New(s.DB()).ListOrders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Order, 0, len(rows))
	for _, row := range rows {
		out = append(out, Order{ID: row.ID, Name: row.Name})
	}
	return out, nil
}

func (sqlcRepository) Get(ctx context.Context, s uow.Session, id int64) (Order, error) {
	row, err := sqlcdb.New(s.DB()).GetOrder(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	return Order{ID: row.ID, Name: row.Name}, nil
}

func (sqlcRepository) Create(ctx context.Context, s uow.Session, name string) (Order, error) {
	row, err := sqlcdb.New(s.DB()).CreateOrder(ctx, name)
	if err != nil {
		return Order{}, err
	}
	return Order{ID: row.ID, Name: row.Name}, nil
}

func (sqlcRepository) Update(ctx context.Context, s uow.Session, id int64, name string) (Order, error) {
	row, err := sqlcdb.New(s.DB()).UpdateOrder(ctx, sqlcdb.UpdateOrderParams{Name: name, ID: id})
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	return Order{ID: row.ID, Name: row.Name}, nil
}

func (sqlcRepository) Delete(ctx context.Context, s uow.Session, id int64) error {
	n, err := sqlcdb.New(s.DB()).DeleteOrder(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
