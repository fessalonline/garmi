package uow

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

// fakeDriver records transaction events; no real database is involved.
type fakeDriver struct {
	mu        sync.Mutex
	events    []string
	beginErr  error
	commitErr error
}

func (d *fakeDriver) log(e string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events = append(d.events, e)
}

func (d *fakeDriver) Events() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.events...)
}

func (d *fakeDriver) Connect(context.Context) (driver.Conn, error) { return &fakeConn{d}, nil }
func (d *fakeDriver) Driver() driver.Driver                        { return nil }

type fakeConn struct{ d *fakeDriver }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (c *fakeConn) Close() error                        { return nil }
func (c *fakeConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}
func (c *fakeConn) BeginTx(_ context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if c.d.beginErr != nil {
		return nil, c.d.beginErr
	}
	if opts.ReadOnly {
		c.d.log("begin(ro)")
	} else {
		c.d.log("begin")
	}
	return &fakeTx{c.d}, nil
}
func (c *fakeConn) ExecContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Result, error) {
	c.d.log("exec:" + q)
	return driver.RowsAffected(1), nil
}

type fakeTx struct{ d *fakeDriver }

func (t *fakeTx) Commit() error {
	t.d.log("commit")
	return t.d.commitErr
}
func (t *fakeTx) Rollback() error { t.d.log("rollback"); return nil }

func open(t *testing.T) (*sql.DB, *fakeDriver) {
	d := &fakeDriver{}
	db := sql.OpenDB(d)
	t.Cleanup(func() { _ = db.Close() })
	return db, d
}

func TestCommitOnSuccess(t *testing.T) {
	db, d := open(t)
	err := New(db).Do(context.Background(), func(ctx context.Context, s Session) error {
		assert.True(t, s.InTx())
		_, err := s.DB().ExecContext(ctx, "insert")
		return err
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"begin", "exec:insert", "commit"}, d.Events())
}

func TestRollbackOnError(t *testing.T) {
	db, d := open(t)
	boom := errors.New("boom")
	err := New(db).Do(context.Background(), func(ctx context.Context, s Session) error {
		_, _ = s.DB().ExecContext(ctx, "insert")
		return boom
	})
	require.ErrorIs(t, err, boom)
	assert.Equal(t, []string{"begin", "exec:insert", "rollback"}, d.Events())
}

func TestRollbackAndRepanic(t *testing.T) {
	db, d := open(t)
	assert.PanicsWithValue(t, "kaboom", func() {
		_ = New(db).Do(context.Background(), func(context.Context, Session) error { panic("kaboom") })
	})
	assert.Equal(t, []string{"begin", "rollback"}, d.Events())
}

func TestNestedDoIsRejected(t *testing.T) {
	db, d := open(t)
	work := New(db)
	var inner error
	err := work.Do(context.Background(), func(ctx context.Context, _ Session) error {
		inner = work.Do(ctx, func(context.Context, Session) error { return nil })
		return nil
	})
	require.NoError(t, err)
	require.ErrorIs(t, inner, ErrNestedUnitOfWork)
	assert.Equal(t, []string{"begin", "commit"}, d.Events())

	// A different UnitOfWork is independent.
	other := New(db)
	err = work.Do(context.Background(), func(ctx context.Context, _ Session) error {
		return other.Do(ctx, func(context.Context, Session) error { return nil })
	})
	require.NoError(t, err)
}

func TestBeginAndCommitErrors(t *testing.T) {
	db, d := open(t)
	d.beginErr = errors.New("no conn")
	called := false
	err := New(db).Do(context.Background(), func(context.Context, Session) error { called = true; return nil })
	require.ErrorContains(t, err, "uow: begin: no conn")
	assert.False(t, called)

	d.beginErr = nil
	d.commitErr = errors.New("serialization failure")
	err = New(db).Do(context.Background(), func(context.Context, Session) error { return nil })
	require.ErrorContains(t, err, "uow: commit: serialization failure")
}

func TestTxOptions(t *testing.T) {
	db, d := open(t)
	err := New(db, WithTxOptions(sql.TxOptions{ReadOnly: true})).Do(context.Background(),
		func(context.Context, Session) error { return nil })
	require.NoError(t, err)
	assert.Equal(t, []string{"begin(ro)", "commit"}, d.Events())
}

func TestSessionIsUnusableAfterDo(t *testing.T) {
	db, _ := open(t)
	var leaked Session
	require.NoError(t, New(db).Do(context.Background(), func(_ context.Context, s Session) error {
		leaked = s
		return nil
	}))
	_, err := leaked.DB().ExecContext(context.Background(), "insert")
	assert.ErrorIs(t, err, sql.ErrTxDone)
}

func TestDirectSession(t *testing.T) {
	db, d := open(t)
	s := Direct(db)
	assert.False(t, s.InTx())
	_, err := s.DB().ExecContext(context.Background(), "update")
	require.NoError(t, err)
	assert.Equal(t, []string{"exec:update"}, d.Events())
}
