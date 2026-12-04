package mcp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fessalonline/garmi/internal/executors"
	"github.com/fessalonline/garmi/internal/generators"
	"github.com/fessalonline/garmi/internal/workspace"
)

// newWorkspace creates a workspace with one library through the generators.
func newWorkspace(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "ws")
	run := func(name string, o generators.Options) {
		gen, _ := generators.Lookup(name)
		ctx := &generators.Context{Root: root, Now: time.Now}
		if name != "workspace" {
			ws, err := workspace.Load(root)
			require.NoError(t, err)
			ctx.Workspace = ws
		}
		plan, err := gen.Run(ctx, o)
		require.NoError(t, err)
		_, err = generators.Apply(root, plan, false, false)
		require.NoError(t, err)
	}
	run("workspace", generators.Options{Name: "ws"})
	run("app", generators.Options{Name: "shared", Kind: "lib"})
	return root
}

func connect(t *testing.T, root string) *sdk.ClientSession {
	t.Helper()
	srv := New(root)
	t.Cleanup(srv.Close)
	st, ct := sdk.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := srv.MCP().Connect(ctx, st, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any, out any) *sdk.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)
	if out != nil && !res.IsError {
		b, err := json.Marshal(res.StructuredContent)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(b, out))
	}
	return res
}

func text(res *sdk.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestToolsAreListed(t *testing.T) {
	cs := connect(t, newWorkspace(t))
	res, err := cs.ListTools(context.Background(), nil)
	require.NoError(t, err)
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		assert.NotEmpty(t, tool.Description)
		assert.NotNil(t, tool.InputSchema)
	}
	sort.Strings(names)
	assert.Equal(t, []string{"affected_projects", "cache_status", "generator_invoke", "resolve_types", "task_runner", "typecheck_gox", "workspace_graph"}, names)
}

func TestTaskRunnerRunsOnlyDeclaredTasks(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	root := newWorkspace(t)
	cs := connect(t, root)

	res := call(t, cs, "task_runner", map[string]any{"project": "shared", "task": "deploy"}, nil)
	require.True(t, res.IsError)
	assert.Contains(t, text(res), `task "deploy" is not declared in libs/shared/project.yaml (declared tasks: build, test, typecheck); task_runner only runs declared tasks`)

	res = call(t, cs, "task_runner", map[string]any{"project": "nope", "task": "test"}, nil)
	require.True(t, res.IsError)

	var out taskOut
	res = call(t, cs, "task_runner", map[string]any{"project": "shared", "task": "test"}, &out)
	require.False(t, res.IsError, text(res))
	assert.True(t, out.OK, out.Log)
	require.Len(t, out.Results, 1)
	assert.Equal(t, "success", out.Results[0].Status)
	assert.Contains(t, out.Log, "shared:test | ok   ws/libs/shared (1 tests)")

	var cache cacheOut
	res = call(t, cs, "cache_status", map[string]any{"project": "shared"}, &cache)
	require.False(t, res.IsError, text(res))
	assert.Equal(t, 1, cache.Entries)
	states := map[string]bool{}
	for _, s := range cache.Tasks {
		states[s.ID] = s.Hit
	}
	assert.Equal(t, map[string]bool{"shared:build": false, "shared:test": true, "shared:typecheck": false}, states)
}

func TestGraphAffectedAndGenerators(t *testing.T) {
	root := newWorkspace(t)
	cs := connect(t, root)

	var g graphOut
	call(t, cs, "workspace_graph", map[string]any{"format": "dot"}, &g)
	require.Len(t, g.Projects, 1)
	assert.Equal(t, "shared", g.Projects[0].Name)
	assert.Contains(t, g.DOT, "digraph")

	var a affectedOut
	call(t, cs, "affected_projects", map[string]any{"files": []string{"libs/shared/shared.go", "README.md"}}, &a)
	assert.Equal(t, []affectedItem{{Project: "shared", Reason: "changed files: libs/shared/shared.go"}}, a.Affected)

	var gen genOut
	res := call(t, cs, "generator_invoke", map[string]any{"generator": "app", "name": "api", "dryRun": true}, &gen)
	require.False(t, res.IsError, text(res))
	assert.True(t, gen.DryRun)
	assert.Contains(t, gen.Created, "apps/api/go.mod")
	assert.NoFileExists(t, filepath.Join(root, "apps/api/go.mod"))

	res = call(t, cs, "generator_invoke", map[string]any{"generator": "workspace"}, nil)
	assert.True(t, res.IsError)
	res = call(t, cs, "generator_invoke", map[string]any{"generator": "nope"}, nil)
	assert.Contains(t, text(res), "available: adapter, app")
}

func TestTypeScriptToolsWithoutToolchain(t *testing.T) {
	root := newWorkspace(t)
	page := filepath.Join(root, "libs/shared/pages/x.gox")
	require.NoError(t, os.MkdirAll(filepath.Dir(page), 0o755))
	require.NoError(t, os.WriteFile(page, []byte("---\nscript: ts\n---\n<p>{{ props.n }}</p>\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "libs/shared/pages/bad.gox"), []byte("{{ x"), 0o644))
	origLook, origCache := executors.LookPath, executors.ToolCacheDir
	t.Cleanup(func() { executors.LookPath, executors.ToolCacheDir = origLook, origCache })
	executors.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	cache := t.TempDir()
	executors.ToolCacheDir = func() (string, error) { return cache, nil }
	t.Setenv(executors.TscEnv, "")

	cs := connect(t, root)
	res := call(t, cs, "typecheck_gox", map[string]any{}, nil)
	require.True(t, res.IsError)
	assert.Contains(t, text(res), "TypeScript 7.1 (native compiler) is not available")

	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"no compiler", map[string]any{"file": "libs/shared/pages/x.gox", "line": 4, "column": 12}, "TypeScript 7.1 (native compiler) is not available"},
		{"not script: ts", map[string]any{"file": "libs/shared/pages/bad.gox", "line": 1, "column": 1}, "is not a `script: ts` page"},
		{"outside TypeScript", map[string]any{"file": "libs/shared/pages/x.gox", "line": 4, "column": 2}, "is not inside TypeScript code"},
		{"outside the workspace projects", map[string]any{"file": "README.md", "line": 1, "column": 1}, "is not in a project"},
	}
	for _, tc := range tests {
		res = call(t, cs, "resolve_types", tc.args, nil)
		require.True(t, res.IsError, tc.name)
		assert.Contains(t, text(res), tc.want, tc.name)
	}
}

// TestResolveTypesRealCompiler runs resolve_types on the native compiler's
// language server named by GARMI_TSC.
func TestResolveTypesRealCompiler(t *testing.T) {
	if os.Getenv(executors.TscEnv) == "" {
		t.Skip("GARMI_TSC is not set")
	}
	root := newWorkspace(t)
	pages := filepath.Join(root, "libs/shared/pages")
	require.NoError(t, os.MkdirAll(pages, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(pages, "x.gox"), []byte("---\nscript: ts\n---\n<script lang=\"ts\">\ninterface Props { count: number }\n</script>\n<p>{{ props.count }}</p>\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(pages, "y.ts"), []byte("import { html } from \"garmi\";\nexport default (p: { n: number }) => html`${p.n}`;\n"), 0o644))

	cs := connect(t, root)
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{".gox expression", map[string]any{"file": "libs/shared/pages/x.gox", "line": 7, "column": 13}, "(property) Props.count: number"},
		{".ts property", map[string]any{"file": "libs/shared/pages/y.ts", "line": 2, "column": 47}, "(property) n: number"},
		{".ts import", map[string]any{"file": "libs/shared/pages/y.ts", "line": 1, "column": 10}, "html(strings: TemplateStringsArray, ...values: unknown[]): SafeHTML"},
	}
	for _, tc := range tests {
		var out resolveOut
		res := call(t, cs, "resolve_types", tc.args, &out)
		require.False(t, res.IsError, "%s: %s", tc.name, text(res))
		assert.Contains(t, out.Type, tc.want, tc.name)
		assert.NotContains(t, out.Type, "HTML-escapes", "%s: only the signature, not the docs", tc.name)
	}
}

func TestHTTPTransport(t *testing.T) {
	srv := New(newWorkspace(t))
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- srv.ServeHTTP(ctx, "127.0.0.1:0", ready) }()
	addr := <-ready
	cs, err := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(ctx, &sdk.StreamableClientTransport{Endpoint: "http://" + addr + "/mcp"}, nil)
	require.NoError(t, err)
	res, err := cs.ListTools(ctx, nil)
	require.NoError(t, err)
	assert.Len(t, res.Tools, 7)
	require.NoError(t, cs.Close())
	cancel()
	require.NoError(t, <-done)
}
