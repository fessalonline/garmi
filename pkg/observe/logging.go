// Package observe provides structured logging for Garmi applications and the
// garmi CLI, built on log/slog.
package observe

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

// Format is a log output format.
type Format string

// Supported formats.
const (
	FormatJSON Format = "json"
	FormatText Format = "text"
)

// Options configures NewLogger.
type Options struct {
	// Level is the minimum level logged. Defaults to Info.
	Level slog.Leveler
	// Format is json (default) or text.
	Format Format
	// Writer receives log output. Defaults to os.Stderr.
	Writer io.Writer
	// AddSource adds file:line to each record.
	AddSource bool
}

// NewLogger returns a structured logger.
func NewLogger(opts Options) *slog.Logger {
	w := opts.Writer
	if w == nil {
		w = os.Stderr
	}
	level := opts.Level
	if level == nil {
		level = slog.LevelInfo
	}
	ho := &slog.HandlerOptions{Level: level, AddSource: opts.AddSource}
	if opts.Format == FormatText {
		return slog.New(slog.NewTextHandler(w, ho))
	}
	return slog.New(slog.NewJSONHandler(w, ho))
}

// ParseLevel parses debug, info, warn/warning or error (case-insensitive).
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, nil
	case "", "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return slog.LevelInfo, fmt.Errorf("observe: unknown log level %q (want debug, info, warn or error)", s)
}

// LevelFromEnv reads a level from the named environment variable (for
// example GARMI_LOG_LEVEL), returning fallback if it is unset or invalid.
func LevelFromEnv(name string, fallback slog.Level) slog.Level {
	v, ok := os.LookupEnv(name)
	if !ok {
		return fallback
	}
	l, err := ParseLevel(v)
	if err != nil {
		return fallback
	}
	return l
}

// WithModule returns a logger that tags every record with module=name.
func WithModule(l *slog.Logger, name string) *slog.Logger {
	return l.With(slog.String("module", name))
}

type ctxKey struct{}

// IntoContext returns a context carrying l.
func IntoContext(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, ctxKey{}, l)
}

// FromContext returns the logger stored by IntoContext, or slog.Default().
func FromContext(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(ctxKey{}).(*slog.Logger); ok && l != nil {
		return l
	}
	return slog.Default()
}
