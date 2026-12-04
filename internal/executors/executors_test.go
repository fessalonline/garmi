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
	"runtime"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"

	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/workspace"
	"github.com/fessalonline/garmi/pkg/gox"
	"github.com/fessalonline/garmi/pkg/mvc"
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
	bin := filepath.Join(dir, "gqlgen@"+ToolGqlgen.Version, "gqlgen"+exeSuffix())
	require.NoError(t, os.MkdirAll(filepath.Dir(bin), 0o755))
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755))

	tests := []struct {
		name string
		get  func() ([]string, error)
	}{
		{"Command", ToolGqlgen.Command},
		{"Ensure", func() ([]string, error) { return ToolGqlgen.Ensure(context.Background(), io.Discard) }},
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
	_, err := ToolGqlgen.Ensure(context.Background(), io.Discard)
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
	assert.Contains(t, out, "typescript: skipped 1 `script: ts` page(s) with 1 <script lang=\"ts\"> block(s), 0 .ts template(s) and 1 other .ts file(s) (--no-typecheck)")
	t.Setenv(NoTypecheckEnv, "")

	// Without the native compiler (no GARMI_TSC, no cached build, no go to
	// build one) the TS part is skipped with the guidance.
	real := os.Getenv(TscEnv)
	t.Setenv(TscEnv, "")
	origLook, origCache := LookPath, ToolCacheDir
	LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	cache := t.TempDir()
	ToolCacheDir = func() (string, error) { return cache, nil }
	out, err = run(nil)
	require.NoError(t, err)
	assert.Contains(t, out, "typescript: skipped 1 `script: ts` page(s)")
	assert.Contains(t, out, "TypeScript 7.1 (native compiler) is not available")
	_, err = run(map[string]any{"requireTS": true})
	assert.ErrorIs(t, err, ErrTscNotAvailable)
	LookPath, ToolCacheDir = origLook, origCache

	// With a compiler (GARMI_TSC), errors are real and mapped to the sources.
	if real == "" {
		t.Skip("set GARMI_TSC to a TypeScript 7.1 native build to run the compiler")
	}
	t.Setenv(TscEnv, real)
	out, err = run(nil)
	require.Error(t, err)
	assert.Contains(t, out, "web/app.ts:1:14: error TS2322")
	assert.NotContains(t, out, "pages/x.gox", "the page is valid")
}

func TestTscCommand(t *testing.T) {
	origLook, origCache := LookPath, ToolCacheDir
	t.Cleanup(func() { LookPath, ToolCacheDir = origLook, origCache })
	cache := t.TempDir()
	ToolCacheDir = func() (string, error) { return cache, nil }
	bin := t.TempDir()
	// A tsc on PATH (here: anything LookPath finds) is never used.
	LookPath = func(name string) (string, error) {
		if name == "tsc" {
			return filepath.Join(bin, "tsc"), nil
		}
		return "", exec.ErrNotFound
	}
	t.Setenv(TscEnv, "")
	_, err := TscCommand(context.Background(), io.Discard, false)
	assert.ErrorIs(t, err, ErrTscNotAvailable)
	_, err = TscCommand(context.Background(), io.Discard, true)
	assert.ErrorIs(t, err, ErrTscNotAvailable, "no go command to build it")
	assert.ErrorIs(t, err, ErrGoNotAvailable)

	// The pinned build in the cache.
	pinned := filepath.Join(cache, ToolTsc.Binary+"@"+ToolTsc.Version, "tsc"+exeSuffix())
	require.NoError(t, os.MkdirAll(filepath.Dir(pinned), 0o755))
	require.NoError(t, os.WriteFile(pinned, []byte("#!/bin/sh\necho Version 7.1.0-beta\n"), 0o755))
	cmd, err := TscCommand(context.Background(), io.Discard, false)
	require.NoError(t, err)
	assert.Equal(t, []string{pinned}, cmd)

	if runtime.GOOS == "windows" {
		t.Skip("GARMI_TSC fakes are shell scripts")
	}
	for _, tc := range []struct {
		version string
		ok      bool
	}{{"Version 7.1.0-beta", true}, {"Version 7.2.0", true}, {"Version 5.9.3", false}, {"nonsense", false}} {
		fake := filepath.Join(t.TempDir(), "tsc")
		require.NoError(t, os.WriteFile(fake, []byte("#!/bin/sh\necho '"+tc.version+"'\n"), 0o755))
		t.Setenv(TscEnv, fake)
		cmd, err := TscCommand(context.Background(), io.Discard, false)
		if tc.ok {
			require.NoError(t, err, tc.version)
			assert.Equal(t, []string{fake}, cmd)
		} else {
			assert.ErrorIs(t, err, ErrTscNotAvailable, tc.version)
		}
	}
}

func TestVersionAtLeast(t *testing.T) {
	for _, tc := range []struct {
		v  string
		ok bool
	}{{"7.1.0-beta", true}, {"7.2.0", true}, {"8.0.0", true}, {"7.0.2", false}, {"5.9.3", false}} {
		assert.Equal(t, tc.ok, versionAtLeast(tc.v, "7.1"), tc.v)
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

// noTsc makes the native compiler unavailable for the test.
func noTsc(t *testing.T) {
	t.Helper()
	origLook, origCache := LookPath, ToolCacheDir
	t.Cleanup(func() { LookPath, ToolCacheDir = origLook, origCache })
	LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	cache := t.TempDir()
	ToolCacheDir = func() (string, error) { return cache, nil }
	t.Setenv(TscEnv, "")
}

const tsPage = `import { html, url, type SafeHTML, type PageOptions } from "garmi";
import { shout } from "../lib/fmt";
export const page = { platforms: ["web", "ios"] } satisfies PageOptions;
export default function render(p: { title: string }): SafeHTML {
  return html` + "`<h1>${shout(p.title)}</h1><a href=\"${url(\"/x\")}\">x</a>`" + `;
}
`

const tsLayout = `import { html, type SafeHTML } from "garmi";
export default function layout(p: { title: string }, content: SafeHTML): SafeHTML {
  return html` + "`<main title=\"${p.title}\">${content}</main>`" + `;
}
`

func TestSSRBuildTSTemplates(t *testing.T) {
	files := map[string]string{
		"pages/index.ts":       tsPage,
		"pages/about.gox":      "<p>{{ title }}</p>\n",
		"layouts/main.ts":      tsLayout,
		"lib/fmt.ts":           "export function shout(s: string): string { return s.toUpperCase(); }\n",
		"views/x/props.gen.ts": "export interface P { a: string }\n",
	}
	readManifest := func(dir string) Manifest {
		b, err := os.ReadFile(filepath.Join(dir, "dist/ssr/manifest.json"))
		require.NoError(t, err)
		var man Manifest
		require.NoError(t, json.Unmarshal(b, &man))
		return man
	}

	t.Run("without a compiler", func(t *testing.T) {
		noTsc(t)
		dir := writeFiles(t, files)
		var out bytes.Buffer
		require.NoError(t, SSRBuild{}.Execute(context.Background(), task(dir, nil), scheduler.Invocation{}, &out))
		assert.Contains(t, out.String(), "0 `script: ts` page(s) and 2 .ts template(s) not compiled")
		man := readManifest(dir)
		assert.Equal(t, []string{"main"}, man.Layouts)
		require.Len(t, man.Pages, 2)
		assert.Equal(t, PageEntry{File: "pages/about.gox", Route: "/about", Engine: gox.EngineScriggo, Script: gox.ScriptGo, SSR: true, Layout: "main", Platforms: []gox.Platform{gox.PlatformWeb}}, man.Pages[0])
		assert.Equal(t, "/", man.Pages[1].Route)
		assert.Equal(t, "main", man.Pages[1].Layout)
		assert.Empty(t, man.Pages[1].Compiled)

		require.NoError(t, os.WriteFile(filepath.Join(dir, "pages/index.gox"), []byte("x"), 0o644))
		err := SSRBuild{}.Execute(context.Background(), task(dir, nil), scheduler.Invocation{}, &out)
		assert.ErrorContains(t, err, "route / is also served by pages/index.gox")
		require.NoError(t, os.Remove(filepath.Join(dir, "pages/index.gox")))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "layouts/main.gox"), []byte("{{ Content() }}"), 0o644))
		err = SSRBuild{}.Execute(context.Background(), task(dir, nil), scheduler.Invocation{}, &out)
		assert.ErrorContains(t, err, `layout "main" is both layouts/main.gox and layouts/main.ts`)
	})

	t.Run("with the compiler", func(t *testing.T) {
		tsc := os.Getenv(TscEnv)
		if tsc == "" {
			t.Skip("set GARMI_TSC to a TypeScript 7.1 native build to run the compiler")
		}
		dir := writeFiles(t, files)
		var out bytes.Buffer
		require.NoError(t, SSRBuild{}.Execute(context.Background(), task(dir, nil), scheduler.Invocation{}, &out), out.String())
		man := readManifest(dir)
		assert.Equal(t, "dist/ssr/ts/pages/index.js", man.Pages[1].Compiled)
		assert.Equal(t, []gox.Platform{gox.PlatformWeb, gox.PlatformIOS}, man.Pages[1].Platforms)

		// The compiled tree renders through mvc.
		v, err := mvc.Load(os.DirFS(dir), mvc.Options{Globals: map[string]any{"title": (*string)(nil)}, CompiledTS: os.DirFS(filepath.Join(dir, "dist/ssr/ts"))})
		require.NoError(t, err)
		require.Empty(t, v.Warnings)
		var html bytes.Buffer
		for _, p := range v.Pages {
			if p.Route == "/" {
				require.NoError(t, p.Template.Render(context.Background(), &html, map[string]any{"title": "a<b"}))
			}
		}
		assert.Equal(t, `<main title="a&lt;b"><h1>A&lt;B</h1><a href="/x">x</a></main>`, html.String())

		// A type error fails the build with the .ts position.
		require.NoError(t, os.WriteFile(filepath.Join(dir, "pages/index.ts"), []byte(strings.Replace(tsPage, "shout(p.title)", "shout(p.nope)", 1)), 0o644))
		err = SSRBuild{}.Execute(context.Background(), task(dir, nil), scheduler.Invocation{}, &out)
		assert.ErrorContains(t, err, "pages/index.ts:5:")
		assert.ErrorContains(t, err, "Property 'nope' does not exist")
	})
}
