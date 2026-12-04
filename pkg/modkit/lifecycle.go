package modkit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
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
// It uses only the standard library (ADR 0009).
type Lifecycle struct {
	mu          sync.Mutex
	hooks       []Hook
	started     bool
	running     int // hooks[:running] have started and not yet stopped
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
	if l.started {
		return ErrLifecycleStarted
	}
	l.hooks = append(l.hooks, hooks...)
	return nil
}

// Start runs every OnStart hook in order. When one fails, the hooks that
// already started are stopped in reverse order and the errors are returned.
func (l *Lifecycle) Start(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.started {
		return ErrLifecycleStarted
	}
	l.started = true
	for _, h := range l.hooks {
		if err := ctx.Err(); err != nil {
			return errors.Join(err, l.stopLocked(context.WithoutCancel(ctx)))
		}
		if h.OnStart != nil {
			if err := h.OnStart(ctx); err != nil {
				return errors.Join(fmt.Errorf("start %s: %w", h.Name, err), l.stopLocked(context.WithoutCancel(ctx)))
			}
		}
		l.running++
	}
	return nil
}

// Stop runs the OnStop hook of every started hook in reverse order and
// returns their errors joined. Stopping a lifecycle that was never started
// is a no-op.
func (l *Lifecycle) Stop(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stopLocked(ctx)
}

func (l *Lifecycle) stopLocked(ctx context.Context) error {
	var errs []error
	for ; l.running > 0; l.running-- {
		h := l.hooks[l.running-1]
		if h.OnStop == nil {
			continue
		}
		if err := h.OnStop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("stop %s: %w", h.Name, err))
		}
	}
	return errors.Join(errs...)
}

// Run starts the lifecycle, blocks until ctx is cancelled or the process
// receives SIGINT/SIGTERM, then stops it within StopTimeout.
func (l *Lifecycle) Run(ctx context.Context) error {
	if err := l.Start(ctx); err != nil {
		return err
	}
	wait, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	<-wait.Done()
	stop()
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), l.StopTimeout)
	defer cancel()
	return l.Stop(stopCtx)
}
