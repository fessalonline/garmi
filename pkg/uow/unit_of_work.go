// Package uow provides an explicit Unit of Work: a session-scoped transaction
// object that callers pass to repository methods.
//
// There are no ambient or proxy transactions. The transaction is never stored
// in context.Context; repositories receive it as an explicit uow.Session
// argument, so transaction scope is always visible at the call site.
package uow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// DBTX is the query surface shared by *sql.DB, *sql.Conn and *sql.Tx. It has
// the same method set as sqlc's generated DBTX interface, so sqlc Queries
// accept it directly: db.New(session.DB()).
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	PrepareContext(ctx context.Context, query string) (*sql.Stmt, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Session is the handle repositories use to run queries.
type Session interface {
	// DB returns the query surface: the transaction inside Do, or the
	// underlying database for a Direct session.
	DB() DBTX
	// InTx reports whether the session is backed by a transaction.
	InTx() bool
}

// UnitOfWork runs a function inside a transaction.
type UnitOfWork interface {
	// Do begins a transaction and calls fn with a Session bound to it. The
	// transaction commits if fn returns nil and rolls back if fn returns an
	// error or panics (the panic is then re-raised). Calling Do again from
	// within fn on the same UnitOfWork returns ErrNestedUnitOfWork.
	Do(ctx context.Context, fn func(ctx context.Context, s Session) error) error
}

// ErrNestedUnitOfWork is returned when Do is called inside another Do of the
// same UnitOfWork. Pass the existing Session down instead.
var ErrNestedUnitOfWork = errors.New("uow: nested unit of work; pass the existing uow.Session to the callee instead of starting a new one")

// Beginner starts transactions; *sql.DB implements it.
type Beginner interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// Option configures a SQL UnitOfWork.
type Option func(*sqlUnitOfWork)

// WithTxOptions sets the isolation level and read-only flag for every transaction.
func WithTxOptions(opts sql.TxOptions) Option {
	return func(u *sqlUnitOfWork) { u.txOpts = &opts }
}

// New returns a UnitOfWork backed by db (usually *sql.DB).
func New(db Beginner, opts ...Option) UnitOfWork {
	u := &sqlUnitOfWork{db: db}
	for _, o := range opts {
		o(u)
	}
	return u
}

type sqlUnitOfWork struct {
	db     Beginner
	txOpts *sql.TxOptions
}

// inFlight marks, in the context passed to fn, that this UnitOfWork is active.
// It carries no transaction and cannot be used to reach one: it exists only so
// that a nested Do can be detected and rejected.
type inFlight struct{ u *sqlUnitOfWork }

func (u *sqlUnitOfWork) Do(ctx context.Context, fn func(ctx context.Context, s Session) error) (err error) {
	if ctx.Value(inFlight{u}) != nil {
		return ErrNestedUnitOfWork
	}
	tx, err := u.db.BeginTx(ctx, u.txOpts)
	if err != nil {
		return fmt.Errorf("uow: begin: %w", err)
	}
	s := &txSession{tx: tx}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()
	if err := fn(context.WithValue(ctx, inFlight{u}, true), s); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
			return errors.Join(err, fmt.Errorf("uow: rollback: %w", rbErr))
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("uow: commit: %w", err)
	}
	return nil
}

type txSession struct{ tx *sql.Tx }

func (s *txSession) DB() DBTX   { return s.tx }
func (s *txSession) InTx() bool { return true }

// Direct returns a Session that runs queries on db without a transaction, for
// single-statement reads and writes that need no atomicity.
func Direct(db DBTX) Session { return directSession{db} }

type directSession struct{ db DBTX }

func (s directSession) DB() DBTX   { return s.db }
func (s directSession) InTx() bool { return false }
