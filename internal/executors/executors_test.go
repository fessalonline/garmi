package executors

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/workspace"
	"github.com/fessalonline/garmi/pkg/tsmap"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for p, c := range files {
		abs := filepath.Join(dir, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(abs), 0o755))
		require.NoError(t, os.WriteFile(abs, []byte(c), 0o644))
	}
	return dir
}

func task(dir string, opts map[string]any) *scheduler.Task {
	return &scheduler.Task{
		Project: &workspace.Project{Name: "web", Dir: dir, Rel: "apps/web"},
		Name:    "x",
		Config:  workspace.TaskConfig{Options: opts},
	}
}

func TestSummarizeTestJSON(t *testing.T) {
	stream := strings.Join([]string{
		`{"Action":"run","Package":"a","Test":"TestOK"}`,
		`{"Action":"pass","Package":"a","Test":"TestOK","Elapsed":0.01}`,
		`{"Action":"pass","Package":"a","Elapsed":0.02}`,
		`{"Action":"run","Package":"b","Test":"TestBad"}`,
		`{"Action":"output","Package":"b","Test":"TestBad","Output":"    b_test.go:9: boom\n"}`,
		`{"Action":"fail","Package":"b","Test":"TestBad","Elapsed":0.01}`,
		`{"Action":"fail","Package":"b","Elapsed":0.03}`,
		`{"Action":"skip","Package":"c"}`,
		`not json is ignored`,
	}, "\n")
	sum := SummarizeTestJSON(strings.NewReader(stream))
	assert.True(t, sum.Failed())
	assert.Equal(t, []string{"b"}, sum.FailedPackages())
	var out bytes.Buffer
	sum.Write(&out)
	assert.Contains(t, out.String(), "ok   a (1 tests)")
	assert.Contains(t, out.String(), "FAIL b")
	assert.Contains(t, out.String(), "b_test.go:9: boom")
}

// isolateToolCache points ToolCacheDir at an empty temporary directory.
func isolateToolCache(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	orig := ToolCacheDir
	t.Cleanup(func() { ToolCacheDir = orig })
	ToolCacheDir = func() (string, error) { return dir, nil }
	return dir
}

func TestToolCommandFallsBackToPinnedGoRun(t *testing.T) {
	isolateToolCache(t)
	orig := LookPath
	t.Cleanup(func() { LookPath = orig })
	notFound := func(string) (string, error) { return "", exec.ErrNotFound }

	LookPath = func(name string) (string, error) {
		if name == "go" {
			return "/usr/bin/go", nil
		}
		return notFound(name)
	}
	argv, err := ToolGqlgen.Command()
	require.NoError(t, err)
	assert.Equal(t, []string{"go", "run", "github.com/99designs/gqlgen@" + ToolGqlgen.Version}, argv)

	LookPath = notFound
	_, err = ToolTempl.Command()
	assert.ErrorIs(t, err, ErrGoNotAvailable)
	assert.Contains(t, err.Error(), "templ is not on PATH")
}

func TestToolPrefersPinnedBuild(t *testing.T) {
	dir := isolateToolCache(t)
	orig := LookPath
	t.Cleanup(func() { LookPath = orig })
	LookPath = func(name string) (string, error) {
		if name == "go" {
			return "/usr/bin/go", nil
		}
		return "", exec.ErrNotFound
	}
	bin := filepath.Join(dir, "air@"+ToolAir.Version, "air"+exeSuffix())
	require.NoError(t, os.MkdirAll(filepath.Dir(bin), 0o755))
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755))

	tests := []struct {
		name string
		get  func() ([]string, error)
	}{
		{"Command", ToolAir.Command},
		{"Ensure", func() ([]string, error) { return ToolAir.Ensure(context.Background(), io.Discard) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			argv, err := tc.get()
			require.NoError(t, err)
			assert.Equal(t, []string{bin}, argv)
		})
	}
}

func TestToolEnsureWithoutGo(t *testing.T) {
	isolateToolCache(t)
	orig := LookPath
	t.Cleanup(func() { LookPath = orig })
	LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	_, err := ToolAir.Ensure(context.Background(), io.Discard)
	assert.ErrorIs(t, err, ErrGoNotAvailable)
}

func TestSSRBuildWritesManifest(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"layouts/main.gox":     "<main>{{ Content() }}</main>\n",
		"pages/index.gox":      "---\nlayout: main\n---\n<h1>Home</h1>\n",
		"pages/users/[id].gox": "<p>user</p>\n",
		"pages/qt.gox":         "---\nengine: quicktemplate\nssr: true\n---\n<p>{{ p.Name }}</p>\n",
	})
	// quicktemplate pages need qtc; make it unavailable so the error is the
	// named one rather than a fake success.
	orig := LookPath
	t.Cleanup(func() { LookPath = orig })
	LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	var out bytes.Buffer
	err := SSRBuild{}.Execute(context.Background(), task(dir, nil), scheduler.Invocation{}, &out)
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrGoNotAvailable), err.Error())

	require.NoError(t, os.Remove(filepath.Join(dir, "pages/qt.gox")))
	out.Reset()
	require.NoError(t, SSRBuild{}.Execute(context.Background(), task(dir, nil), scheduler.Invocation{}, &out))
	b, err := os.ReadFile(filepath.Join(dir, "dist/ssr/manifest.json"))
	require.NoError(t, err)
	var man Manifest
	require.NoError(t, json.Unmarshal(b, &man))
	assert.Equal(t, []string{"main"}, man.Layouts)
	require.Len(t, man.Pages, 2)
	assert.Equal(t, "/", man.Pages[0].Route)
	assert.Equal(t, "/users/:id", man.Pages[1].Route)
}

func TestSSRBuildReportsTemplateErrors(t *testing.T) {
	dir := writeFiles(t, map[string]string{"pages/bad.gox": "{% if %}\n"})
	err := SSRBuild{}.Execute(context.Background(), task(dir, nil), scheduler.Invocation{}, &bytes.Buffer{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "pages/bad.gox")
}

func TestTypecheckTypeScript(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"pages/x.gox": "---\nscript: ts\n---\n<script lang=\"ts\">const n: number = 1</script>\n<p>{{ n }}</p>\n",
		"web/app.ts":  "export const a: string = 1\n",
	})
	run := func(opts map[string]any) (string, error) {
		var out bytes.Buffer
		err := Typecheck{}.Execute(context.Background(), task(dir, opts), scheduler.Invocation{}, &out)
		return out.String(), err
	}

	t.Setenv(NoTypecheckEnv, "1")
	out, err := run(nil)
	require.NoError(t, err)
	assert.Contains(t, out, "typescript: skipped 1 `script: ts` page(s) with 1 <script lang=\"ts\"> block(s) and 1 .ts file(s) (--no-typecheck)")
	t.Setenv(NoTypecheckEnv, "")

	// Without TypeScript 7.1 the TS part is skipped with the install guidance.
	orig := tsmap.LookPath
	tsmap.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	out, err = run(nil)
	require.NoError(t, err)
	assert.Contains(t, out, "typescript: skipped 1 `script: ts` page(s)")
	assert.Contains(t, out, "npm install --save-dev typescript@^7.1")
	_, err = run(map[string]any{"requireTS": true})
	assert.ErrorIs(t, err, tsmap.ErrTsgoNotInstalled)
	tsmap.LookPath = orig

	// With the toolchain (GARMI_TYPESCRIPT or node_modules), errors are real.
	if _, lerr := tsmap.Locate(dir, dir); lerr == nil {
		out, err = run(nil)
		require.Error(t, err)
		assert.Contains(t, out, "web/app.ts:1:14: error TS2322")
	}
}

func TestFingerprintChangesWithContent(t *testing.T) {
	dir := writeFiles(t, map[string]string{"a.go": "package a", "dist/x": "ignored"})
	pats := []string{"**", "!dist/**"}
	f1, err := Fingerprint([]string{dir}, pats)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "dist/x"), []byte("changed"), 0o644))
	f2, _ := Fingerprint([]string{dir}, pats)
	assert.Equal(t, f1, f2, "excluded files do not count")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a // edit"), 0o644))
	f3, _ := Fingerprint([]string{dir}, pats)
	assert.NotEqual(t, f1, f3)
}
