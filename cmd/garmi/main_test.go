package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestMCPOverStdio builds the garmi binary, starts `garmi ai mcp` in a new
// workspace, and lists its tools over stdio with the Go SDK client.
func TestMCPOverStdio(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "garmi")
	build := exec.Command("go", "build", "-o", bin, ".")
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))

	ws := filepath.Join(dir, "ws")
	out, err = exec.Command(bin, "new", ws).CombinedOutput()
	require.NoError(t, err, string(out))

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.Command(bin, "ai", "mcp")
	cmd.Dir = ws
	cmd.Stderr = os.Stderr
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "garmi-test"}, nil).Connect(ctx, &sdk.CommandTransport{Command: cmd}, nil)
	require.NoError(t, err)
	defer cs.Close()

	init := cs.InitializeResult()
	require.NotNil(t, init)
	assert.Equal(t, "garmi", init.ServerInfo.Name)
	assert.Contains(t, init.Instructions, "task_runner")

	res, err := cs.ListTools(ctx, nil)
	require.NoError(t, err)
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	assert.Equal(t, []string{"affected_projects", "cache_status", "generator_invoke", "resolve_types", "task_runner", "typecheck_gox", "workspace_graph"}, names)

	call, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "workspace_graph", Arguments: map[string]any{}})
	require.NoError(t, err)
	assert.False(t, call.IsError)
}
