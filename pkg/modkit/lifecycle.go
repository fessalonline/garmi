package modkit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.uber.org/fx"
)

// Hook is a named pair of lifecycle callbacks. Either callback may be nil.
type Hook struct {
	Name    string
	OnStart func(context.Context) error
	OnStop  func(context.Context) error
}

// ErrLifecycleStarted is returned when hooks are appended after Start.
var ErrLifecycleStarted = errors.New("modkit: lifecycle already started")

// Lifecycle runs OnStart hooks in registration order and OnStop hooks in reverse
// order. If an OnStart hook fails, the hooks that already started are stopped.
//
// It is backed by go.uber.org/fx, used strictly for lifecycle management: the
// fx.App contains a single fx.Invoke that appends hooks and never provides or
// resolves any dependency.
type Lifecycle struct {
	mu          sync.Mutex
	hooks       []Hook
	app         *fx.App
	StopTimeout time.Duration
}

// NewLifecycle returns an empty Lifecycle with a 15s default stop timeout.
func NewLifecycle() *Lifecycle {
	return &Lifecycle{StopTimeout: 15 * time.Second}
}

// Append registers hooks. It fails once the lifecycle has started.
func (l *Lifecycle) Append(hooks ...Hook) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.app != nil {
		return ErrLifecycleStarted
	}
	l.hooks = append(l.hooks, hooks...)
	return nil
}

// Start runs every OnStart hook in order.
func (l *Lifecycle) Start(ctx context.Context) error {
	l.mu.Lock()
	if l.app != nil {
		l.mu.Unlock()
		return ErrLifecycleStarted
	}
	hooks := append([]Hook(nil), l.hooks...)
	app := fx.New(
		fx.NopLogger,
		fx.Invoke(func(lc fx.Lifecycle) {
			for _, h := range hooks {
				lc.Append(toFxHook(h))
			}
		}),
	)
	l.app = app
	l.mu.Unlock()
	if err := app.Err(); err != nil {
		return fmt.Errorf("modkit: building lifecycle: %w", err)
	}
	return app.Start(ctx)
}

// Stop runs every OnStop hook in reverse order. Stopping a lifecycle that was
// never started is a no-op.
func (l *Lifecycle) Stop(ctx context.Context) error {
	l.mu.Lock()
	app := l.app
	l.mu.Unlock()
	if app == nil {
		return nil
	}
	return app.Stop(ctx)
}

// Run starts the lifecycle, blocks until ctx is cancelled or the process
// receives SIGINT/SIGTERM, then stops it within StopTimeout.
func (l *Lifecycle) Run(ctx context.Context) error {
	if err := l.Start(ctx); err != nil {
		return err
	}
	l.mu.Lock()
	app := l.app
	l.mu.Unlock()
	select {
	case <-ctx.Done():
	case <-app.Wait():
	}
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.StopTimeout)
	defer cancel()
	return l.Stop(stopCtx)
}

func toFxHook(h Hook) fx.Hook {
	var fh fx.Hook
	if h.OnStart != nil {
		fh.OnStart = func(ctx context.Context) error {
			if err := h.OnStart(ctx); err != nil {
				return fmt.Errorf("start %s: %w", h.Name, err)
			}
			return nil
		}
	}
	if h.OnStop != nil {
		fh.OnStop = func(ctx context.Context) error {
			if err := h.OnStop(ctx); err != nil {
				return fmt.Errorf("stop %s: %w", h.Name, err)
			}
			return nil
		}
	}
	return fh
}
