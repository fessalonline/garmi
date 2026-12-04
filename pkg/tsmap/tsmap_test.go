package tsmap

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"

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

func newProject(t *testing.T, src string) (*Project, *Page) {
	t.Helper()
	dir := t.TempDir()
	doc := gox.MustParse("pages/stats.gox", []byte(src))
	p, err := NewPage(doc, dir, "pages/stats.gox", "pages/stats.gox")
	require.NoError(t, err)
	return &Project{Dir: dir, Pages: []*Page{p}}, p
}

func TestParseDiagnostics(t *testing.T) {
	proj, p := newProject(t, page)
	require.NoError(t, os.MkdirAll(filepath.Join(proj.Dir, "web"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(proj.Dir, "web/util.ts"), []byte("export const n: number = \"😀\" + x;\n"), 0o644))

	gen := p.Module.Source
	off := strings.Index(gen, "label(props.title)") + len("label(")
	line := strings.Count(gen[:off], "\n") + 1
	col := UTF16Offset(gen, off) - UTF16Offset(gen, strings.LastIndexByte(gen[:off], '\n')+1) + 1
	genRel := "dist/ts/gox/pages/stats.gox.ts"
	output := genRel + "(" + strconv.Itoa(line) + "," + strconv.Itoa(col) + "): error TS2345: Argument of type 'string' is not assignable to parameter of type 'number'.\n" +
		"web/util.ts(1,33): error TS2304: Cannot find name 'x'.\n" +
		"  Did you mean 'n'?\n" +
		"error TS5023: Unknown compiler option 'foo'.\n"
	var got []string
	for _, d := range ParseDiagnostics(output, proj.Dir, proj.Pages) {
		got = append(got, d.String())
	}
	assert.Equal(t, []string{
		"error TS5023: Unknown compiler option 'foo'.",
		"pages/stats.gox:9:" + strconv.Itoa(strings.Index("<p>{{ label(props.title) }}</p>", "props")+1) + ": error TS2345: Argument of type 'string' is not assignable to parameter of type 'number'.",
		// Column 33 in UTF-16 units is byte column 35: the emoji is 2 units, 4 bytes.
		"web/util.ts:1:35: error TS2304: Cannot find name 'x'.\n  Did you mean 'n'?",
	}, got)
	assert.Equal(t, 3, Errors(ParseDiagnostics(output, proj.Dir, proj.Pages)))
}

func TestConfig(t *testing.T) {
	proj, _ := newProject(t, page)
	proj.Files = []string{filepath.Join(proj.Dir, "web", "util.ts")}
	b, err := proj.Config()
	require.NoError(t, err)
	var cfg struct {
		CompilerOptions map[string]any `json:"compilerOptions"`
		Files           []string       `json:"files"`
	}
	require.NoError(t, json.Unmarshal(b, &cfg))
	assert.Equal(t, []string{"garmi.d.ts", "../../web/util.ts", "gox/pages/stats.gox.ts"}, cfg.Files)
	assert.Equal(t, "../..", cfg.CompilerOptions["rootDir"])
	assert.Equal(t, "../ssr/ts", cfg.CompilerOptions["outDir"])
	assert.Equal(t, "commonjs", cfg.CompilerOptions["module"])
	assert.Equal(t, true, cfg.CompilerOptions["noEmitOnError"])
	assert.Equal(t, []any{}, cfg.CompilerOptions["types"])

	require.NoError(t, proj.Write())
	for _, f := range []string{ConfigFile, DeclFile, GenDir + "/pages/stats.gox.ts"} {
		assert.FileExists(t, filepath.Join(proj.Dir, filepath.FromSlash(f)))
	}
	assert.Equal(t, filepath.Join(proj.Dir, "dist/ssr/ts/web/util.js"), proj.Emitted(proj.Files[0]))
}

// TestRealCompiler drives the native TypeScript 7.1 compiler end to end. It
// runs when GARMI_TSC names a build (go install
// github.com/microsoft/TypeScript/tsc/cmd/tsc@<pin>).
func TestRealCompiler(t *testing.T) {
	tsc := os.Getenv("GARMI_TSC")
	if tsc == "" {
		t.Skip("GARMI_TSC is not set")
	}
	proj, _ := newProject(t, page)
	tsPath := filepath.Join(proj.Dir, "web", "util.ts")
	require.NoError(t, os.MkdirAll(filepath.Dir(tsPath), 0o755))
	require.NoError(t, os.WriteFile(tsPath, []byte("export const n: number = \"😀\";\n"), 0o644))
	proj.Files = []string{tsPath}

	diags, err := proj.Compile(context.Background(), []string{tsc}, false)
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

	// Fixed: it compiles, and the output runs on goja.
	fixed := gox.MustParse("pages/stats.gox", []byte(strings.Replace(page, "label(props.title)", "label(props.title.length)", 1)))
	p2, err := NewPage(fixed, proj.Dir, "pages/stats.gox", "pages/stats.gox")
	require.NoError(t, err)
	proj.Pages, proj.Files = []*Page{p2}, nil
	diags, err = proj.Compile(context.Background(), []string{tsc}, true)
	require.NoError(t, err)
	assert.Empty(t, diags)
	js, err := os.ReadFile(proj.Emitted(p2.Path))
	require.NoError(t, err)
	tmpl, err := gox.NewGoja(gox.GojaOptions{CompiledJS: func(d *gox.Document) ([]byte, error) {
		return append([]byte(gox.CompiledJSHeader(d)), js...), nil
	}}).Compile(fixed)
	require.NoError(t, err)
	var out bytes.Buffer
	require.NoError(t, tmpl.Render(context.Background(), &out, map[string]any{"title": "Hi", "count": 3}))
	assert.Equal(t, "\n<h1>HI</h1>\n<p>2 items</p>\n<p>3 items</p>\n", out.String())
}
