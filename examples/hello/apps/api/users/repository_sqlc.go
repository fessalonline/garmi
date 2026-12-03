package users

import (
	"context"
	"database/sql"
	"errors"

	"github.com/fessalonline/garmi/pkg/uow"

	"hello/apps/api/users/sqlcdb"
)

// sqlcRepository is the sqlc adapter for Repository. Queries run on the
// session's DBTX, so they join the caller's unit of work.
type sqlcRepository struct{}

// NewRepository returns the sqlc-backed Repository.
func NewRepository() Repository { return sqlcRepository{} }

func (sqlcRepository) Get(ctx context.Context, s uow.Session, id int64) (User, error) {
	row, err := sqlcdb.New(s.DB()).GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	return User{ID: row.ID, Name: row.Name}, nil
}

func (sqlcRepository) Create(ctx context.Context, s uow.Session, name string) (User, error) {
	row, err := sqlcdb.New(s.DB()).CreateUser(ctx, name)
	if err != nil {
		return User{}, err
	}
	return User{ID: row.ID, Name: row.Name}, nil
}
