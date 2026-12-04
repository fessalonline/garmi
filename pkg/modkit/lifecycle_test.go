package modkit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func recorder(events *[]string, name string, startErr error) Hook {
	return Hook{
		Name: name,
		OnStart: func(context.Context) error {
			*events = append(*events, "start:"+name)
			return startErr
		},
		OnStop: func(context.Context) error {
			*events = append(*events, "stop:"+name)
			return nil
		},
	}
}

func TestLifecycleOrder(t *testing.T) {
	var events []string
	lc := NewLifecycle()
	require.NoError(t, lc.Append(recorder(&events, "db", nil), recorder(&events, "http", nil)))
	ctx := context.Background()
	require.NoError(t, lc.Start(ctx))
	require.ErrorIs(t, lc.Append(Hook{Name: "late"}), ErrLifecycleStarted)
	require.NoError(t, lc.Stop(ctx))
	assert.Equal(t, []string{"start:db", "start:http", "stop:http", "stop:db"}, events)
}

func TestLifecycleStartFailureRollsBack(t *testing.T) {
	var events []string
	boom := errors.New("boom")
	lc := NewLifecycle()
	require.NoError(t, lc.Append(
		recorder(&events, "db", nil),
		recorder(&events, "cache", boom),
		recorder(&events, "http", nil),
	))
	err := lc.Start(context.Background())
	require.ErrorIs(t, err, boom)
	assert.Contains(t, err.Error(), "start cache")
	assert.Equal(t, []string{"start:db", "start:cache", "stop:db"}, events)
}

func TestLifecycleStopWithoutStart(t *testing.T) {
	require.NoError(t, NewLifecycle().Stop(context.Background()))
}

func TestLifecycleRunStopsOnCancel(t *testing.T) {
	var events []string
	lc := NewLifecycle()
	require.NoError(t, lc.Append(recorder(&events, "svc", nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- lc.Run(ctx) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	assert.Equal(t, []string{"start:svc", "stop:svc"}, events)
}
