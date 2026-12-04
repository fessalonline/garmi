package observe

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestJSONLoggerWithModule(t *testing.T) {
	var buf bytes.Buffer
	l := WithModule(NewLogger(Options{Writer: &buf, Level: slog.LevelDebug}), "users")
	l.Debug("loaded", slog.Int("count", 3))

	var rec map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &rec))
	assert.Equal(t, "DEBUG", rec["level"])
	assert.Equal(t, "loaded", rec["msg"])
	assert.Equal(t, "users", rec["module"])
	assert.Equal(t, float64(3), rec["count"])
}

func TestLevelFiltersAndTextFormat(t *testing.T) {
	var buf bytes.Buffer
	l := NewLogger(Options{Writer: &buf, Format: FormatText, Level: slog.LevelWarn})
	l.Info("hidden")
	l.Warn("shown")
	assert.NotContains(t, buf.String(), "hidden")
	assert.Contains(t, buf.String(), "level=WARN msg=shown")
}

func TestParseLevel(t *testing.T) {
	for in, want := range map[string]slog.Level{
		"debug": slog.LevelDebug, "INFO": slog.LevelInfo, "": slog.LevelInfo,
		"warn": slog.LevelWarn, "Warning": slog.LevelWarn, "error": slog.LevelError,
	} {
		got, err := ParseLevel(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	_, err := ParseLevel("loud")
	assert.ErrorContains(t, err, `unknown log level "loud"`)
}

func TestLevelFromEnv(t *testing.T) {
	t.Setenv("GARMI_TEST_LEVEL", "error")
	assert.Equal(t, slog.LevelError, LevelFromEnv("GARMI_TEST_LEVEL", slog.LevelInfo))
	t.Setenv("GARMI_TEST_LEVEL", "bogus")
	assert.Equal(t, slog.LevelInfo, LevelFromEnv("GARMI_TEST_LEVEL", slog.LevelInfo))
	assert.Equal(t, slog.LevelWarn, LevelFromEnv("GARMI_TEST_UNSET_LEVEL", slog.LevelWarn))
}

func TestContextRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	l := NewLogger(Options{Writer: &buf})
	ctx := IntoContext(context.Background(), l)
	assert.Same(t, l, FromContext(ctx))
	assert.Same(t, slog.Default(), FromContext(context.Background()))
}
