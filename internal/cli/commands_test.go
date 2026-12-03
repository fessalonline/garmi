package cli

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func garmi(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := NewRootCommand(&out, &out)
	cmd.SetArgs(append([]string{"-C", dir}, args...))
	err := cmd.Execute()
	return out.String(), err
}

func TestCLIScaffoldAndInspect(t *testing.T) {
	base := t.TempDir()
	out, err := garmi(t, base, "new", "ws", "--ai=claude,codex")
	require.NoError(t, err, out)
	assert.Contains(t, out, "CREATE garmi.yaml")
	ws := filepath.Join(base, "ws")

	out, err = garmi(t, ws, "g", "app", "api", "--dry-run")
	require.NoError(t, err)
	assert.Contains(t, out, "(dry run) CREATE apps/api/go.mod")
	assert.NoFileExists(t, filepath.Join(ws, "apps/api/go.mod"))

	for _, args := range [][]string{
		{"g", "app", "api"},
		{"g", "app", "shared", "--kind", "lib"},
		{"g", "module", "users", "-p", "api", "--with-repository"},
		{"g", "controller", "users", "-p", "api", "-m", "users"},
		{"g", "wire", "-p", "api"},
	} {
		out, err := garmi(t, ws, args...)
		require.NoError(t, err, "%v: %s", args, out)
	}
	_, err = garmi(t, ws, "g", "module", "users", "-p", "api")
	assert.ErrorContains(t, err, "already exists")

	out, err = garmi(t, ws, "list")
	require.NoError(t, err)
	assert.Contains(t, out, "api")
	assert.Contains(t, out, "libs/shared")

	out, err = garmi(t, ws, "graph", "--json")
	require.NoError(t, err)
	assert.Contains(t, out, `"shared"`)

	out, err = garmi(t, ws, "lint", "boundaries")
	require.NoError(t, err, out)
	assert.Contains(t, out, "1 feature module(s)")

	_, err = garmi(t, ws, "graph", "deps", "nope")
	assert.Error(t, err)

	out, err = garmi(t, ws, "cache", "stats")
	require.NoError(t, err)
	assert.Contains(t, out, "entries:     0")
}
