package cli

import (
	"bytes"
	"os"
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

func TestCLIAI(t *testing.T) {
	base := t.TempDir()
	out, err := garmi(t, base, "new", "ws", "--ai=claude,codex")
	require.NoError(t, err, out)
	assert.Contains(t, out, "CREATE    claude   .claude/skills/garmi-module/SKILL.md")
	assert.Contains(t, out, "UPDATE    claude   AGENTS.md")
	ws := filepath.Join(base, "ws")
	assert.FileExists(t, filepath.Join(ws, ".claude/skills/garmi-module/SKILL.md"))
	assert.FileExists(t, filepath.Join(ws, ".codex/agents/garmi-backend-architect.toml"))

	out, err = garmi(t, ws, "ai", "sync", "--check")
	require.NoError(t, err, out)
	assert.Contains(t, out, "in sync")

	skill := filepath.Join(ws, ".agents/skills/garmi-cache/SKILL.md")
	require.NoError(t, os.WriteFile(skill, []byte("---\nname: garmi-cache\ndescription: mine\n---\n"), 0o644))
	out, err = garmi(t, ws, "ai", "sync", "--check")
	require.Error(t, err)
	assert.Contains(t, out, "MODIFIED  codex    .agents/skills/garmi-cache/SKILL.md")

	out, err = garmi(t, ws, "ai", "add", "garmi-ts-templates")
	require.NoError(t, err, out)
	assert.FileExists(t, filepath.Join(ws, ".claude/skills/garmi-ts-pages/SKILL.md"))
	assert.Contains(t, out, "garmi-cache", "add re-syncs and repairs drift")
	out, err = garmi(t, ws, "ai", "remove", "garmi-ts-templates")
	require.NoError(t, err, out)
	assert.NoFileExists(t, filepath.Join(ws, ".claude/skills/garmi-ts-pages/SKILL.md"))
	_, err = garmi(t, ws, "ai", "add", "garmi-mobile")
	assert.ErrorContains(t, err, "Phase 4")

	out, err = garmi(t, ws, "ai", "status")
	require.NoError(t, err)
	assert.Contains(t, out, "targets: claude, codex")
	assert.Contains(t, out, "drift:   none")

	require.NoError(t, os.Remove(filepath.Join(ws, ".mcp.json")))
	out, err = garmi(t, ws, "ai", "doctor")
	require.NoError(t, err, out)
	assert.Contains(t, out, "warning [claude] MCP config missing")

	out, err = garmi(t, ws, "ai", "init", "--targets=cursor")
	require.NoError(t, err, out)
	assert.FileExists(t, filepath.Join(ws, ".cursor/skills/garmi-module/SKILL.md"))
	assert.NoDirExists(t, filepath.Join(ws, ".claude/skills"))
}
