// Package schedulertest provides test doubles for the scheduler.
package schedulertest

import (
	"context"
	"io"
	"sync"

	"github.com/fessalonline/garmi/internal/scheduler"
)

// FakeExecutor is a scheduler.Executor whose behaviour is set by its funcs.
// A nil func returns zero values. It records how often each method ran.
type FakeExecutor struct {
	ExecName    string
	PrepareFunc func(ctx context.Context, t *scheduler.Task) (scheduler.Invocation, error)
	ExecuteFunc func(ctx context.Context, t *scheduler.Task, inv scheduler.Invocation, out io.Writer) error

	mu                      sync.Mutex
	prepareCalls, execCalls int
}

// Name implements scheduler.Executor.
func (f *FakeExecutor) Name() string { return f.ExecName }

// Prepare implements scheduler.Executor.
func (f *FakeExecutor) Prepare(ctx context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	f.mu.Lock()
	f.prepareCalls++
	f.mu.Unlock()
	if f.PrepareFunc == nil {
		return scheduler.Invocation{}, nil
	}
	return f.PrepareFunc(ctx, t)
}

// Execute implements scheduler.Executor.
func (f *FakeExecutor) Execute(ctx context.Context, t *scheduler.Task, inv scheduler.Invocation, out io.Writer) error {
	f.mu.Lock()
	f.execCalls++
	f.mu.Unlock()
	if f.ExecuteFunc == nil {
		return nil
	}
	return f.ExecuteFunc(ctx, t, inv, out)
}

// Calls returns how many times Prepare and Execute ran.
func (f *FakeExecutor) Calls() (prepare, execute int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prepareCalls, f.execCalls
}
