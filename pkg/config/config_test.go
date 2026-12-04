package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestLayered(t *testing.T) {
	src := Layered(Map{"A": "first"}, nil, Map{"A": "second", "B": "b"})
	tests := []struct {
		key    string
		want   string
		wantOK bool
	}{
		{"A", "first", true},
		{"B", "b", true},
		{"C", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.key, func(t *testing.T) {
			v, ok := src.Lookup(tc.key)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.want, v)
		})
	}
}

func TestOS(t *testing.T) {
	t.Setenv("GARMI_CONFIG_TEST", "x")
	v, ok := OS().Lookup("GARMI_CONFIG_TEST")
	assert.True(t, ok)
	assert.Equal(t, "x", v)
}

func TestParseDotEnv(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    Map
		wantErr string
	}{
		{"plain", "A=1\nB = two \n", Map{"A": "1", "B": "two"}, ""},
		{"comments and blanks", "# c\n\nA=1 # trailing\nB=x#y\n", Map{"A": "1", "B": "x#y"}, ""},
		{"export", "export A=1\n", Map{"A": "1"}, ""},
		{"quotes", "A=\"a b # c\"\nB='x' # note\nC=\"\"\n", Map{"A": "a b # c", "B": "x", "C": ""}, ""},
		{"empty value", "A=\n", Map{"A": ""}, ""},
		{"no equals", "A=1\nNOPE\n", nil, "test.env:2: invalid .env line"},
		{"bad key", "1A=x\n", nil, "test.env:1"},
		{"unterminated", "A=\"x\n", nil, "unterminated quote"},
		{"text after quote", "A='x' y\n", nil, "text after closing quote"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseDotEnv("test.env", []byte(tc.in))
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.ErrorIs(t, err, ErrDotEnvSyntax)
				assert.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestDotEnvFile(t *testing.T) {
	dir := t.TempDir()
	m, err := DotEnv(filepath.Join(dir, "missing.env"))
	require.NoError(t, err, "a missing file is empty")
	assert.Empty(t, m)

	p := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(p, []byte("A=1\n"), 0o600))
	m, err = DotEnv(p)
	require.NoError(t, err)
	assert.Equal(t, Map{"A": "1"}, m)
}

func TestReader(t *testing.T) {
	src := Map{
		"APP_NAME": "shop", "APP_N": "42", "APP_ON": "true", "APP_WAIT": "1m30s",
		"APP_URL": "https://example.com/api", "APP_KEY": "s3cret", "APP_EMPTY": "",
	}
	r := NewReader(src, "APP_")
	assert.Equal(t, "APP_NAME", r.Key("NAME"))
	assert.Equal(t, "shop", r.String("NAME", "def"))
	assert.Equal(t, "def", r.String("EMPTY", "def"), "empty counts as unset")
	assert.Equal(t, 42, r.Int("N", 1))
	assert.Equal(t, 7, r.Int("NONE", 7))
	assert.True(t, r.Bool("ON", false))
	assert.Equal(t, 90*time.Second, r.Duration("WAIT", 0))
	assert.Equal(t, "https://example.com/api", r.URL("URL", "").String())
	assert.Equal(t, "http://localhost:1", r.URL("NONE", "http://localhost:1").String())
	assert.Nil(t, r.URL("NONE", ""))
	assert.Equal(t, "s3cret", r.Secret("KEY", "").Reveal())
	require.NoError(t, r.Err())

	assert.Equal(t, "X", NewReader(Map{"X": "v"}, "").Key("X"), "no prefix")
	assert.Equal(t, "v", NewReader(nil, "").String("X", "v"), "nil source is empty")
}

func TestReaderCollectsEveryError(t *testing.T) {
	src := Map{"P_N": "many", "P_ON": "maybe", "P_WAIT": "soon", "P_URL": "not a url", "P_EMPTY": ""}
	r := NewReader(src, "P").Require("TOKEN", "EMPTY", "N")
	tests := []struct {
		name string
		read func()
		want string
	}{
		{"int", func() { assert.Equal(t, 3, r.Int("N", 3)) }, `P_N: invalid setting: "many" is not a valid integer`},
		{"bool", func() { r.Bool("ON", false) }, `P_ON: invalid setting: "maybe" is not a valid boolean`},
		{"duration", func() { r.Duration("WAIT", time.Second) }, `P_WAIT: invalid setting: "soon" is not a valid duration`},
		{"url", func() { assert.Nil(t, r.URL("URL", "")) }, `P_URL: invalid setting: "not a url" is not a valid absolute URL`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.read()
			assert.ErrorContains(t, r.Err(), tc.want)
		})
	}
	err := r.Err()
	assert.ErrorIs(t, err, ErrMissing)
	assert.ErrorIs(t, err, ErrInvalid)
	assert.ErrorContains(t, err, "P_TOKEN: required setting is not set")
	assert.ErrorContains(t, err, "P_EMPTY: required setting is not set")
	assert.NotContains(t, err.Error(), "P_N: required", "N is set")
}

func TestSecretIsRedacted(t *testing.T) {
	type cfg struct {
		User string
		Key  Secret
	}
	c := cfg{User: "ada", Key: "s3cret"}
	var logs bytes.Buffer
	slog.New(slog.NewTextHandler(&logs, nil)).Info("config", "key", c.Key, "cfg", c)
	js, err := json.Marshal(c)
	require.NoError(t, err)

	for name, out := range map[string]string{
		"%v":   fmt.Sprintf("%v", c),
		"%+v":  fmt.Sprintf("%+v", c),
		"%#v":  fmt.Sprintf("%#v", c),
		"%s":   fmt.Sprintf("%s", c.Key),
		"slog": logs.String(),
		"json": string(js),
	} {
		t.Run(name, func(t *testing.T) {
			assert.NotContains(t, out, "s3cret")
			assert.Contains(t, out, "***")
		})
	}
	assert.Equal(t, "s3cret", c.Key.Reveal())
	assert.False(t, c.Key.IsZero())
}
