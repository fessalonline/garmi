package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func affectedFixture(t *testing.T) (*Workspace, *Graph) {
	root := writeTree(t, map[string]string{
		"garmi.yaml":               "version: 1\ndiscovery: [\"apps/*\", \"libs/*\"]\nglobalInputs: [go.work]\n",
		"apps/web/project.yaml":    project("web", "ui"),
		"apps/api/project.yaml":    project("api", "shared"),
		"libs/ui/project.yaml":     project("ui", "shared"),
		"libs/shared/project.yaml": project("shared"),
		"libs/solo/project.yaml":   project("solo"),
	})
	ws, err := Load(root)
	require.NoError(t, err)
	g, err := NewGraph(ws)
	require.NoError(t, err)
	return ws, g
}

func TestComputeAffectedWalksDependents(t *testing.T) {
	ws, g := affectedFixture(t)
	got := ComputeAffected(ws, g, []string{"libs/shared/x.go", "README.md"})
	var lines []string
	for _, a := range got {
		lines = append(lines, a.Project+": "+a.Reason())
	}
	assert.Equal(t, []string{
		"api: depends on changed project shared (via api -> shared)",
		"shared: changed files: libs/shared/x.go",
		"ui: depends on changed project shared (via ui -> shared)",
		"web: depends on changed project shared (via web -> ui -> shared)",
	}, lines)
}

func TestComputeAffectedGlobalAndNone(t *testing.T) {
	ws, g := affectedFixture(t)
	all := ComputeAffected(ws, g, []string{"go.work"})
	assert.Len(t, all, 5)
	assert.Equal(t, "global input go.work changed", all[0].Reason())
	assert.Empty(t, ComputeAffected(ws, g, []string{"docs/x.md"}))
	solo := ComputeAffected(ws, g, []string{"libs/solo/a", "libs/solo/b", "libs/solo/c", "libs/solo/d"})
	require.Len(t, solo, 1)
	assert.Equal(t, "changed files: libs/solo/a, libs/solo/b, libs/solo/c and 1 more", solo[0].Reason())
}

func TestGitChanges(t *testing.T) {
	ws, _ := affectedFixture(t)
	gitRoot := filepath.Dir(ws.Root)
	wsName := filepath.Base(ws.Root)
	run := func(_ context.Context, dir, name string, args ...string) ([]byte, error) {
		switch strings.Join(args, " ") {
		case "rev-parse --show-toplevel":
			return []byte(gitRoot + "\n"), nil
		case "merge-base main HEAD":
			return []byte("abc123\n"), nil
		case "diff --name-only abc123":
			return []byte(wsName + "/libs/shared/x.go\nother/y.go\n"), nil
		case "ls-files --others --exclude-standard":
			return []byte(wsName + "/apps/web/new.gox\n" + wsName + "/libs/shared/x.go\n"), nil
		}
		return nil, fmt.Errorf("unexpected: %s %v in %s", name, args, dir)
	}
	files, err := GitChanges(context.Background(), run, ws.Root, "main")
	require.NoError(t, err)
	assert.Equal(t, []string{"apps/web/new.gox", "libs/shared/x.go"}, files)
}
