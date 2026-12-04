package ai

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func files(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	require.NoError(t, filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		require.NoError(t, err)
		if !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	}))
	sort.Strings(out)
	return out
}

func read(t *testing.T, root, rel string) string {
	b, err := os.ReadFile(filepath.Join(root, rel))
	require.NoError(t, err)
	return string(b)
}

func initWS(t *testing.T, targets ...string) (string, *Manifest) {
	t.Helper()
	root := t.TempDir()
	m := DefaultManifest(targets)
	require.NoError(t, m.Validate())
	require.NoError(t, m.Save(root))
	_, err := Sync(root, m, false)
	require.NoError(t, err)
	return root, m
}

func TestInitWritesExactTargetPaths(t *testing.T) {
	root, _ := initWS(t, "claude", "cursor", "copilot", "codex")
	got := files(t, root)
	skills := []string{"garmi-affected", "garmi-cache", "garmi-controller", "garmi-deploy", "garmi-generator", "garmi-graphql", "garmi-islands",
		"garmi-module", "garmi-mvc", "garmi-page", "garmi-persistence", "garmi-routing", "garmi-ssr", "garmi-testing", "garmi-wasm"}
	agents := []string{"garmi-backend-architect", "garmi-frontend-builder", "garmi-fullstack-feature", "garmi-release-engineer"}
	want := []string{".claude/rules/gox.md", ".codex/config.toml", ".cursor/mcp.json", ".cursor/rules/gox.mdc",
		".github/copilot-instructions.md", ".mcp.json", ".vscode/mcp.json", "AGENTS.md", "CLAUDE.md", "garmi-ai.lock", "garmi-ai.yaml"}
	for _, s := range skills {
		want = append(want, ".claude/skills/"+s+"/SKILL.md", ".agents/skills/"+s+"/SKILL.md")
	}
	for _, a := range agents {
		want = append(want, ".claude/agents/"+a+".md", ".cursor/agents/"+a+".md", ".github/agents/"+a+".agent.md", ".codex/agents/"+a+".toml")
	}
	sort.Strings(want)
	assert.Equal(t, want, got)

	assert.True(t, strings.HasPrefix(read(t, root, ".claude/skills/garmi-module/SKILL.md"), "---\nname: garmi-module\n"))
	assert.Contains(t, read(t, root, "CLAUDE.md"), "@AGENTS.md")
	assert.Contains(t, read(t, root, "AGENTS.md"), "`task_runner` only runs tasks declared")
	assert.Contains(t, read(t, root, ".mcp.json"), `"args": [`)
	assert.Contains(t, read(t, root, ".vscode/mcp.json"), `"servers"`)
	assert.Contains(t, read(t, root, ".codex/config.toml"), "[mcp_servers.garmi]\ncommand = \"garmi\"\nargs = [\"ai\", \"mcp\"]")
	assert.Contains(t, read(t, root, ".codex/agents/garmi-release-engineer.toml"), "developer_instructions = \"\"\"\n")
	assert.Contains(t, read(t, root, ".cursor/rules/gox.mdc"), "globs: \"**/*.gox\"")
}

func TestSkillPlacementPerTargetSet(t *testing.T) {
	root, _ := initWS(t, "cursor")
	assert.FileExists(t, filepath.Join(root, ".cursor/skills/garmi-module/SKILL.md"), "cursor alone uses .cursor/skills")
	assert.NoDirExists(t, filepath.Join(root, ".agents"))

	root, _ = initWS(t, "copilot")
	assert.FileExists(t, filepath.Join(root, ".github/skills/garmi-module/SKILL.md"), "copilot alone writes .github/skills")
	root, _ = initWS(t, "copilot", "claude")
	assert.NoDirExists(t, filepath.Join(root, ".github/skills"), "copilot discovers .claude/skills")
}

func TestCheckDetectsDriftAndSyncRepairs(t *testing.T) {
	root, m := initWS(t, "claude", "codex")
	r, err := Check(root, m)
	require.NoError(t, err)
	assert.Empty(t, r.Drift(), "check right after init is clean")

	skill := filepath.Join(root, ".claude/skills/garmi-cache/SKILL.md")
	require.NoError(t, os.WriteFile(skill, []byte(read(t, root, ".claude/skills/garmi-cache/SKILL.md")+"\nhand edit\n"), 0o644))
	r, err = Check(root, m)
	require.NoError(t, err)
	require.Len(t, r.Drift(), 1)
	assert.Equal(t, StateModified, r.Drift()[0].State)
	assert.Equal(t, ".claude/skills/garmi-cache/SKILL.md", r.Drift()[0].Path)

	require.NoError(t, os.Remove(filepath.Join(root, ".codex/agents/garmi-frontend-builder.toml")))
	r, _ = Check(root, m)
	assert.Equal(t, 1, r.Count(StateMissing))

	_, err = Sync(root, m, false)
	require.NoError(t, err)
	r, _ = Check(root, m)
	assert.Empty(t, r.Drift())
	assert.NotContains(t, read(t, root, ".claude/skills/garmi-cache/SKILL.md"), "hand edit")
}

func TestUserContentIsPreservedAndConflictsRefused(t *testing.T) {
	root := t.TempDir()
	write := func(rel, s string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, rel), []byte(s), 0o644))
	}
	write("AGENTS.md", "# My project\n\nOwn rules.\n")
	write("CLAUDE.md", "@AGENTS.md\n\nMore notes.\n")
	write(".mcp.json", `{"mcpServers": {"db": {"command": "db-mcp"}}}`)
	write(".codex/config.toml", "model = \"x\"\n")
	write(".claude/agents/garmi-backend-architect.md", "mine\n")
	m := DefaultManifest([]string{"claude", "codex"})
	require.NoError(t, m.Validate())

	_, err := Sync(root, m, false)
	var ce *ConflictError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, []string{".claude/agents/garmi-backend-architect.md"}, ce.Paths)

	require.NoError(t, os.Remove(filepath.Join(root, ".claude/agents/garmi-backend-architect.md")))
	_, err = Sync(root, m, false)
	require.NoError(t, err)
	agents := read(t, root, "AGENTS.md")
	assert.True(t, strings.HasPrefix(agents, "# My project\n\nOwn rules.\n\n<!-- garmi:ai:begin"))
	assert.Equal(t, "@AGENTS.md\n\nMore notes.\n", read(t, root, "CLAUDE.md"), "already imports AGENTS.md: untouched")
	mcp := read(t, root, ".mcp.json")
	assert.Contains(t, mcp, `"db"`)
	assert.Contains(t, mcp, `"garmi"`)
	assert.True(t, strings.HasPrefix(read(t, root, ".codex/config.toml"), "model = \"x\"\n\n# garmi:ai:begin"))

	// Dropping a target removes its fragments and keeps the user's content.
	m.Targets = []string{"claude"}
	_, err = Sync(root, m, false)
	require.NoError(t, err)
	assert.Equal(t, "model = \"x\"\n", read(t, root, ".codex/config.toml"))
	assert.NoDirExists(t, filepath.Join(root, ".codex/agents"))
	assert.NoDirExists(t, filepath.Join(root, ".agents"))
	assert.Contains(t, read(t, root, "AGENTS.md"), "garmi:ai:begin", "claude still uses the AGENTS.md block")

	m.Targets = []string{"codex"}
	m.MCP.Disabled = true
	_, err = Sync(root, m, false)
	require.NoError(t, err)
	assert.Equal(t, "{\n  \"mcpServers\": {\n    \"db\": {\n      \"command\": \"db-mcp\"\n    }\n  }\n}\n", read(t, root, ".mcp.json"))
}

func TestPacksAddRemoveAndValidation(t *testing.T) {
	root, m := initWS(t, "claude")
	m.Packs = append(m.Packs, "garmi-ts-templates")
	_, err := Sync(root, m, false)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(root, ".claude/skills/garmi-ts-pages/SKILL.md"))
	m.Packs = m.Packs[:1]
	_, err = Sync(root, m, false)
	require.NoError(t, err)
	assert.NoDirExists(t, filepath.Join(root, ".claude/skills/garmi-ts-pages"))
	assert.NoDirExists(t, filepath.Join(root, ".claude/skills/garmi-cache"))
	assert.DirExists(t, filepath.Join(root, ".claude/skills/garmi-module"))

	bad := &Manifest{Version: 1, Targets: []string{"vim"}, Packs: []string{"garmi-mobile", "nope"}, MCP: MCP{Transport: "ws"}}
	err = bad.Validate()
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown target "vim"`)
	assert.NotContains(t, err.Error(), `unknown pack "garmi-mobile"`, "the mobile pack exists")
	assert.Contains(t, err.Error(), `unknown pack "nope"`)
	assert.Contains(t, err.Error(), "mcp.transport")
}

func TestDoctor(t *testing.T) {
	orig := DoctorLookPath
	t.Cleanup(func() { DoctorLookPath = orig })
	DoctorLookPath = func(string) (string, error) { return "", exec.ErrNotFound }

	root, _ := initWS(t, "claude", "codex")
	byText := func(fs []Finding) string {
		var b strings.Builder
		for _, f := range fs {
			b.WriteString(f.String() + "\n")
		}
		return b.String()
	}
	out := byText(Doctor(root))
	assert.NotContains(t, out, "error ")
	assert.Contains(t, out, "garmi is not on PATH")

	require.NoError(t, os.Remove(filepath.Join(root, ".mcp.json")))
	skill := filepath.Join(root, ".claude/skills/garmi-cache/SKILL.md")
	require.NoError(t, os.WriteFile(skill, []byte("---\nname: Garmi Cache\n---\nbody\n"), 0o644))
	fs := Doctor(root)
	out = byText(fs)
	assert.Contains(t, out, "warning [claude] MCP config missing: .mcp.json has no garmi server")
	assert.Contains(t, out, "error   [claude] .claude/skills/garmi-cache/SKILL.md: frontmatter: name \"Garmi Cache\" must be lowercase")
	assert.Contains(t, out, "differ from garmi-ai.yaml")
}
