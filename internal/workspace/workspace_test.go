package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

// writeTree writes files (slash paths -> content) under a temp dir.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}
	return root
}

const baseConfig = `version: 1
discovery: ["apps/*", "libs/*"]
targetDefaults:
  build:
    executor: go-build
    inputs: ["**/*.go"]
    outputs: ["dist/**"]
    dependsOn: ["^build"]
    env: [GOFLAGS]
`

func project(name string, deps ...string) string {
	return fmt.Sprintf("name: %s\nkind: lib\ndependencies: [%s]\ntasks:\n  build: {}\n", name, strings.Join(deps, ", "))
}

func TestLoadDiscoversProjects(t *testing.T) {
	root := writeTree(t, map[string]string{
		"garmi.yaml":               baseConfig,
		"go.work":                  "go 1.24\n\nuse (\n\t./apps/api // the api\n\t./libs/shared\n\t../outside\n)\n",
		"apps/api/project.yaml":    project("api", "shared"),
		"apps/api/go.mod":          "module example.com/api\n\ngo 1.24\n",
		"libs/shared/project.yaml": project("shared"),
		"libs/shared/go.mod":       "module example.com/shared\n",
		"libs/ui/project.yaml":     project("ui"),
		"libs/ui/package.json":     `{"name": "@ws/ui"}`,
		"other/x/project.yaml":     project("ignored"),
	})
	ws, err := Load(root)
	require.NoError(t, err)
	assert.Equal(t, []string{"api", "shared", "ui"}, ws.Names())
	assert.Equal(t, []string{"apps/api", "libs/shared", "../outside"}, ws.GoWorkUse)

	api, _ := ws.Project("api")
	assert.Equal(t, "apps/api", api.Rel)
	assert.Equal(t, "example.com/api", api.GoModule)
	assert.True(t, api.InGoWork)
	ui, _ := ws.Project("ui")
	assert.Equal(t, "@ws/ui", ui.PackageName)

	owner, ok := ws.OwnerOf("apps/api/cmd/main.go")
	require.True(t, ok)
	assert.Equal(t, "api", owner.Name)
	_, ok = ws.OwnerOf("README.md")
	assert.False(t, ok)

	task, ok := ws.Config.ResolveTask(api.Config, "build")
	require.True(t, ok)
	assert.Equal(t, "go-build", task.Executor)
	assert.Equal(t, []string{"^build"}, task.DependsOn)
	assert.Equal(t, []string{"GOFLAGS"}, task.Env)
	_, ok = ws.Config.ResolveTask(api.Config, "deploy")
	assert.False(t, ok, "tasks exist only when declared in project.yaml")

	found, err := Find(filepath.Join(root, "apps", "api"))
	require.NoError(t, err)
	assert.Equal(t, root, found)
}

func TestLoadErrors(t *testing.T) {
	tests := map[string]struct {
		files map[string]string
		want  string
	}{
		"unknown dependency": {map[string]string{
			"garmi.yaml": baseConfig, "apps/a/project.yaml": project("a", "nope"),
		}, `dependency "nope" is not a project`},
		"duplicate name": {map[string]string{
			"garmi.yaml": baseConfig, "apps/a/project.yaml": project("a"), "libs/a/project.yaml": project("a"),
		}, `project name "a" is used by both`},
		"unknown field": {map[string]string{
			"garmi.yaml": baseConfig, "apps/a/project.yaml": "name: a\ntargets: {}\n",
		}, `line 2, column 1: unknown field "targets"`},
		"bad name": {map[string]string{
			"garmi.yaml": baseConfig, "apps/a/project.yaml": "name: A_b\n",
		}, "name must match"},
		"bad version":  {map[string]string{"garmi.yaml": "version: 2\n"}, "version must be 1"},
		"bad parallel": {map[string]string{"garmi.yaml": "version: 1\nparallel: lots\n"}, "parallel must be"},
		"escaping glob": {map[string]string{
			"garmi.yaml": baseConfig, "apps/a/project.yaml": "name: a\ntasks:\n  build:\n    inputs: [\"../x\"]\n",
		}, "must stay inside the project"},
		"go.mod not in go.work": {map[string]string{
			"garmi.yaml": baseConfig, "go.work": "go 1.24\nuse ./apps/a\n",
			"apps/a/project.yaml": project("a"), "apps/a/go.mod": "module a\n",
			"apps/b/project.yaml": project("b"), "apps/b/go.mod": "module b\n",
		}, "apps/b: has a go.mod but is not listed in go.work"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeTree(t, tt.files))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
	_, err := Find(t.TempDir())
	assert.ErrorIs(t, err, ErrNoWorkspace)
}

func TestGraphQueriesAndRenderers(t *testing.T) {
	g, err := BuildGraph([]string{"web", "api", "shared", "ui"}, []Edge{
		{From: "web", To: "ui"}, {From: "web", To: "shared"},
		{From: "api", To: "shared"}, {From: "ui", To: "shared"},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"shared", "api", "ui", "web"}, g.TopoOrder())
	assert.Equal(t, []string{"shared", "ui"}, g.TransitiveDeps("web"))
	assert.Equal(t, []string{"api", "ui", "web"}, g.TransitiveDependents("shared"))
	assert.Equal(t, []string{"api", "ui", "web"}, g.Dependents("shared"))

	assert.Contains(t, g.DOT(), `"web" -> "ui";`)
	js, err := g.JSON()
	require.NoError(t, err)
	assert.Contains(t, string(js), `"web": [`)
	assert.Equal(t, "api\n└── shared\nshared\nui\n└── shared\nweb\n├── shared\n└── ui\n    └── shared\n", g.ASCII())
}

func TestGraphRejectsCycleNamingIt(t *testing.T) {
	_, err := BuildGraph([]string{"a", "b", "c"}, []Edge{{From: "a", To: "b"}, {From: "b", To: "c"}, {From: "c", To: "a"}})
	var ce *CycleError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, "dependency cycle: a -> b -> c -> a", err.Error())

	root := writeTree(t, map[string]string{
		"garmi.yaml":          baseConfig,
		"apps/x/project.yaml": project("x", "y"),
		"libs/y/project.yaml": project("y", "x"),
	})
	ws, err := Load(root)
	require.NoError(t, err)
	_, err = NewGraph(ws)
	assert.EqualError(t, err, "dependency cycle: x -> y -> x")
}

// fakeRunner serves canned go command output.
func fakeRunner(responses map[string]string) CommandRunner {
	return func(_ context.Context, dir, name string, args ...string) ([]byte, error) {
		key := filepath.Base(dir) + ": " + name + " " + strings.Join(args, " ")
		out, ok := responses[key]
		if !ok {
			return nil, fmt.Errorf("unexpected command %q", key)
		}
		return []byte(out), nil
	}
}

func TestValidateWithToolAnalyzer(t *testing.T) {
	root := writeTree(t, map[string]string{
		"garmi.yaml":               baseConfig,
		"go.work":                  "go 1.24\nuse (\n./apps/api\n./libs/shared\n./libs/db\n)\n",
		"apps/api/project.yaml":    project("api", "shared"),
		"apps/api/go.mod":          "module ex/api\n",
		"libs/shared/project.yaml": project("shared"),
		"libs/shared/go.mod":       "module ex/shared\n",
		"libs/db/project.yaml":     project("db"),
		"libs/db/go.mod":           "module ex/db\n",
		"libs/web/project.yaml":    project("webui"),
		"libs/web/package.json":    `{"name":"webui","dependencies":{"@x/kit":"1","left-pad":"1"}}`,
		"libs/kit/project.yaml":    project("kit"),
		"libs/kit/package.json":    `{"name":"@x/kit"}`,
	})
	ws, err := Load(root)
	require.NoError(t, err)
	base := filepath.Base(root)
	mods := fmt.Sprintf(`{"Path":"ex/api","Main":true,"Dir":%q}
{"Path":"ex/shared","Main":true,"Dir":%q}
{"Path":"ex/db","Main":true,"Dir":%q}
{"Path":"golang.org/x/text","Dir":"/mod/x"}`,
		filepath.Join(root, "apps/api"), filepath.Join(root, "libs/shared"), filepath.Join(root, "libs/db"))
	analyzer := ToolAnalyzer{Run: fakeRunner(map[string]string{
		base + ": go list -m -json all": mods,
		base + ": go mod graph":         "ex/api ex/shared\nex/api golang.org/x/text@v0.1.0\n",
		"api: go list -e -deps -json ./...": `{"ImportPath":"ex/shared/util","Module":{"Path":"ex/shared"},"DepOnly":true}
{"ImportPath":"ex/db/store","Module":{"Path":"ex/db"},"DepOnly":true,"Imports":["ex/shared/util"]}
{"ImportPath":"ex/api/server","Module":{"Path":"ex/api"},"Imports":["ex/shared/util","ex/db/store","fmt"]}`,
		"shared: go list -e -deps -json ./...": `{"ImportPath":"ex/shared/util","Module":{"Path":"ex/shared"}}`,
		"db: go list -e -deps -json ./...": `{"ImportPath":"ex/shared/util","Module":{"Path":"ex/shared"},"DepOnly":true}
{"ImportPath":"ex/db/store","Module":{"Path":"ex/db"},"Imports":["ex/shared/util"]}`,
	})}

	edges, err := analyzer.Analyze(context.Background(), ws)
	require.NoError(t, err)
	assert.Contains(t, edges, Edge{From: "api", To: "db", Source: SourceGoImport, Reason: "package ex/api/server imports ex/db/store"})
	assert.Contains(t, edges, Edge{From: "api", To: "shared", Source: SourceGoMod, Reason: "go.mod of ex/api requires ex/shared"})
	assert.Contains(t, edges, Edge{From: "webui", To: "kit", Source: SourcePackageJSON, Reason: "package.json depends on @x/kit"})

	rep, err := Validate(context.Background(), ws, analyzer)
	require.NoError(t, err)
	require.False(t, rep.OK())
	assert.Nil(t, rep.Cycle)
	var undeclared []string
	for _, e := range rep.Undeclared {
		undeclared = append(undeclared, e.From+"->"+e.To)
	}
	assert.Equal(t, []string{"api->db", "db->shared", "webui->kit"}, undeclared)
	assert.Contains(t, rep.Err().Error(), `api depends on db (go-import: package ex/api/server imports ex/db/store) but api's project.yaml does not declare it; add "db" to its dependencies`)
}

func TestValidateDetectsInferredCycle(t *testing.T) {
	root := writeTree(t, map[string]string{
		"garmi.yaml":          baseConfig,
		"apps/a/project.yaml": project("a", "b"),
		"libs/b/project.yaml": project("b"),
	})
	ws, err := Load(root)
	require.NoError(t, err)
	rep, err := Validate(context.Background(), ws, staticAnalyzer{{From: "b", To: "a", Source: SourceGoImport, Reason: "x"}})
	require.NoError(t, err)
	require.NotNil(t, rep.Cycle)
	assert.Contains(t, rep.Err().Error(), "dependency cycle: a -> b -> a")
}

type staticAnalyzer []Edge

func (s staticAnalyzer) Analyze(context.Context, *Workspace) ([]Edge, error) { return s, nil }

func TestMatchAndGlob(t *testing.T) {
	for _, c := range []struct {
		pat, name string
		want      bool
	}{
		{"**/*.go", "main.go", true},
		{"**/*.go", "a/b/c.go", true},
		{"*.go", "a/b.go", false},
		{"dist/**", "dist/bin/app", true},
		{"dist/", "dist/app", true},
		{"apps/*", "apps/api", true},
		{"apps/*", "apps/api/x", false},
		{"a/**/z", "a/z", true},
		{"a/**/z", "a/b/c/z", true},
	} {
		assert.Equal(t, c.want, Match(c.pat, c.name), "%s ~ %s", c.pat, c.name)
	}
	root := writeTree(t, map[string]string{
		"a.go": "", "x/b.go": "", "x/b_test.go": "", ".git/c.go": "", "node_modules/d.go": "", "e.txt": "",
	})
	got, err := Glob(root, []string{"**/*.go", "!**/*_test.go"})
	require.NoError(t, err)
	assert.Equal(t, []string{"a.go", "x/b.go"}, got)
}
