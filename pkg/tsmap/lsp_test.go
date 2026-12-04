package tsmap

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestLSPPosition(t *testing.T) {
	src := "a\nxé€😀y\n"
	tests := []struct {
		off, line, char int
	}{
		{0, 0, 0},
		{2, 1, 0},
		{strings.Index(src, "y"), 1, 5}, // é and € are one unit each, 😀 two
		{len(src) + 5, 2, 0},
	}
	for _, tc := range tests {
		l, c := LSPPosition(src, tc.off)
		assert.Equal(t, []int{tc.line, tc.char}, []int{l, c}, "offset %d", tc.off)
	}
}

func TestHoverText(t *testing.T) {
	tests := []struct{ raw, want string }{
		{`{"kind":"markdown","value":"` + "```ts\\nconst a: number\\n```\\ndocs" + `"}`, "const a: number"},
		{`"plain"`, "plain"},
		{`[{"language":"typescript","value":"let b: string"}]`, "let b: string"},
		{`null`, ""},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, hoverText([]byte(tc.raw)), tc.raw)
	}
}

// TestRealLSP hovers in a `script: ts` page and a .ts template with the
// native compiler named by GARMI_TSC.
func TestRealLSP(t *testing.T) {
	tsc := os.Getenv("GARMI_TSC")
	if tsc == "" {
		t.Skip("GARMI_TSC is not set")
	}
	proj, p := newProject(t, page)
	tpl := filepath.Join(proj.Dir, "views", "x", "show.ts")
	require.NoError(t, os.MkdirAll(filepath.Dir(tpl), 0o755))
	tplSrc := "import { html } from \"garmi\";\nexport default (p: { n: number }) => html`${p.n}`;\n"
	require.NoError(t, os.WriteFile(tpl, []byte(tplSrc), 0o644))
	proj.Files = []string{tpl}
	require.NoError(t, proj.Write())

	l, err := StartLSP(context.Background(), []string{tsc}, proj.Dir)
	require.NoError(t, err)
	defer l.Close()

	off, ok := p.Module.ToGenerated(10, strings.Index("<p>{{ label(props.count) }}</p>", "label")+1)
	require.True(t, ok)
	line, char := LSPPosition(p.Module.Source, off)
	h, err := l.Hover(p.Path, line, char)
	require.NoError(t, err)
	assert.Equal(t, "function label(n: number): string", h)

	line, char = LSPPosition(tplSrc, strings.Index(tplSrc, "p.n")+2)
	h, err = l.Hover(tpl, line, char)
	require.NoError(t, err)
	assert.Contains(t, h, "n: number")

	// A changed file is re-read before hovering.
	require.NoError(t, os.WriteFile(tpl, []byte(strings.Replace(tplSrc, "n: number", "n: string", 1)), 0o644))
	h, err = l.Hover(tpl, line, char)
	require.NoError(t, err)
	assert.Contains(t, h, "n: string")
}
