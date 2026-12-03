package tsmap

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/fessalonline/garmi/pkg/gox"
)

func TestOffsets(t *testing.T) {
	src := "ab\nx😀y = 1\n"
	// line 1: x(1 unit) 😀(2 units) y
	assert.Equal(t, 3+1+4, ByteOffset(src, 1, 3), "after the emoji")
	assert.Equal(t, 3, UTF16Offset(src, 3))
	assert.Equal(t, 3+3, UTF16Offset(src, 3+1+4))
	assert.Equal(t, len(src), ByteOffset(src, 9, 0))
}

func TestVersionAtLeast(t *testing.T) {
	assert.True(t, versionAtLeast("7.1.0-beta", "7.1"))
	assert.True(t, versionAtLeast("7.2.0", "7.1"))
	assert.True(t, versionAtLeast("8.0.0", "7.1"))
	assert.False(t, versionAtLeast("7.0.2", "7.1"))
	assert.False(t, versionAtLeast("5.9.3", "7.1"))
}

func TestLocateReportsErrTsgoNotInstalled(t *testing.T) {
	orig := LookPath
	t.Cleanup(func() { LookPath = orig })
	t.Setenv("GARMI_TYPESCRIPT", "")

	LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	_, err := Locate(t.TempDir(), "/")
	require.ErrorIs(t, err, ErrTsgoNotInstalled)
	assert.Contains(t, err.Error(), "node was not found")
	assert.Contains(t, err.Error(), "--no-typecheck")

	LookPath = func(string) (string, error) { return "/usr/bin/node", nil }
	root := t.TempDir()
	old := filepath.Join(root, "node_modules", "typescript")
	require.NoError(t, os.MkdirAll(old, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(old, "package.json"), []byte(`{"version":"5.9.3"}`), 0o644))
	sub := filepath.Join(root, "apps", "web")
	require.NoError(t, os.MkdirAll(sub, 0o755))
	_, err = Locate(sub, root)
	require.ErrorIs(t, err, ErrTsgoNotInstalled)
	assert.Contains(t, err.Error(), "is 5.9.3; need >= 7.1")

	require.NoError(t, os.WriteFile(filepath.Join(old, "package.json"), []byte(`{"version":"7.1.0-beta"}`), 0o644))
	tc, err := Locate(sub, root)
	require.NoError(t, err)
	assert.Equal(t, old, tc.TypeScriptDir)
}

const page = `---
script: ts
---
<script lang="ts">
interface Props { title: string; count: number }
function label(n: number): string { return n + " items"; }
</script>
<h1>{{ props.title.toUpperCase() }}</h1>
<p>{{ label(props.title) }}</p>
<p>{{ label(props.count) }}</p>
`

// TestRealToolchain drives TypeScript 7.1 end to end. It needs Node.js and
// typescript>=7.1 (node_modules above this package, or GARMI_TYPESCRIPT).
func TestRealToolchain(t *testing.T) {
	wd, _ := os.Getwd()
	tc, err := Locate(wd, "/")
	if errors.Is(err, ErrTsgoNotInstalled) {
		t.Skipf("TypeScript 7.1 toolchain not available: %v", err)
	}
	require.NoError(t, err)

	dir := t.TempDir()
	goxPath := filepath.Join(dir, "pages", "stats.gox")
	require.NoError(t, os.MkdirAll(filepath.Dir(goxPath), 0o755))
	require.NoError(t, os.WriteFile(goxPath, []byte(page), 0o644))
	tsPath := filepath.Join(dir, "web", "util.ts")
	require.NoError(t, os.MkdirAll(filepath.Dir(tsPath), 0o755))
	require.NoError(t, os.WriteFile(tsPath, []byte("export const n: number = \"😀\";\n"), 0o644))

	s, err := Start(context.Background(), tc, dir)
	require.NoError(t, err)
	defer s.Close()

	doc := gox.MustParse("pages/stats.gox", []byte(page))
	p, err := NewPage(doc, goxPath, "pages/stats.gox")
	require.NoError(t, err)
	c := &Checker{Session: s}
	diags, err := c.Check([]*Page{p}, []string{tsPath}, func(f string) string { r, _ := filepath.Rel(dir, f); return r })
	require.NoError(t, err)
	var got []string
	for _, d := range diags {
		got = append(got, d.String())
	}
	col := strings.Index("<p>{{ label(props.title) }}</p>", "props") + 1
	assert.Equal(t, []string{
		"pages/stats.gox:9:" + strconv.Itoa(col) + ": error TS2345: Argument of type 'string' is not assignable to parameter of type 'number'.",
		"web/util.ts:1:14: error TS2322: Type 'string' is not assignable to type 'number'.",
	}, got)

	typ, err := c.TypeAt(p, 10, strings.Index("<p>{{ label(props.count) }}</p>", "label")+1)
	require.NoError(t, err)
	assert.Equal(t, "(n: number) => string", typ)
	_, err = c.TypeAt(p, 8, 1)
	assert.ErrorContains(t, err, "not inside TypeScript code")

	// Incremental: fix the page and re-check through the same snapshot.
	fixed := gox.MustParse("pages/stats.gox", []byte(strings.Replace(page, "label(props.title)", "label(props.title.length)", 1)))
	p2, err := NewPage(fixed, goxPath, "pages/stats.gox")
	require.NoError(t, err)
	diags, err = c.Check([]*Page{p2}, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, diags)

	// Transpile and run on goja.
	js, err := Transpile(s, p2)
	require.NoError(t, err)
	tmpl, err := gox.NewGoja(gox.GojaOptions{CompiledJS: func(*gox.Document) ([]byte, error) { return js, nil }}).Compile(fixed)
	require.NoError(t, err)
	var out bytes.Buffer
	require.NoError(t, tmpl.Render(context.Background(), &out, map[string]any{"title": "Hi", "count": 3}))
	assert.Equal(t, "\n<h1>HI</h1>\n<p>2 items</p>\n<p>3 items</p>\n", out.String())
}
