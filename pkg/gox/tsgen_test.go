package gox

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

const tsPage = `---
script: ts
---
<script lang="ts">
interface Props { title: string; items: string[] }
const upper = (s: string): string => s.toUpperCase();
</script>
<h1>{{ upper(props.title) }}</h1>
{% for (const it of props.items) { %}<li>{{ it }}</li>{% } %}
{# comment #}{{ raw("<b>ok</b>") }}
`

func TestGenerateTSAndPositionMapping(t *testing.T) {
	doc := MustParse("pages/stats.gox", []byte(tsPage))
	m, err := GenerateTS(doc)
	require.NoError(t, err)
	assert.Contains(t, m.Source, "interface Props { title: string; items: string[] }")
	assert.NotContains(t, m.Source, "type Props = Record", "a declared Props is used as is")
	assert.Contains(t, m.Source, "export function render(props: Props, __out: GoxOut): void {")
	assert.Contains(t, m.Source, "__out.expr(( upper(props.title) ));")
	assert.Contains(t, m.Source, " for (const it of props.items) { \n")
	assert.NotContains(t, m.Source, "comment")

	// Every mapped range is the same text on both sides.
	for _, mp := range m.Mappings {
		assert.Equal(t, doc.Source[mp.SrcOffset:mp.SrcOffset+mp.Len], m.Source[mp.GenOffset:mp.GenOffset+mp.Len])
	}
	// "props.title" on .gox line 8 round-trips.
	line, col := 8, strings.Index("<h1>{{ upper(props.title) }}</h1>", "props")+1
	gen, ok := m.ToGenerated(line, col)
	require.True(t, ok)
	assert.True(t, strings.HasPrefix(m.Source[gen:], "props.title"))
	assert.Equal(t, SourcePos{Line: line, Col: col, Mapped: true}, m.ToSource(gen))

	_, ok = m.ToGenerated(8, 1) // "<h1>" is HTML, not TypeScript
	assert.False(t, ok)
	pos := m.ToSource(strings.Index(m.Source, "export function render"))
	assert.False(t, pos.Mapped, "scaffolding maps to the nearest code, flagged")

	plain := MustParse("p.gox", []byte("---\nscript: ts\n---\n<p>{{ props.x }}</p>"))
	pm, err := GenerateTS(plain)
	require.NoError(t, err)
	assert.Contains(t, pm.Source, "type Props = Record<string, any>;")

	_, err = GenerateTS(MustParse("g.gox", []byte("<p>{{ x }}</p>")))
	assert.Error(t, err)
}

// jsFor is what TypeScript's transpileModule emits for tsPage (CommonJS,
// ES2017), written by hand so this test does not need Node.js. The real
// pipeline is tested in pkg/tsmap.
const jsFor = `"use strict";
Object.defineProperty(exports, "__esModule", { value: true });
exports.render = render;
const upper = (s) => s.toUpperCase();
function render(props, __out) {
__out.text("\n<h1>");
__out.expr(( upper(props.title) ));
__out.text("</h1>\n");
 for (const it of props.items) { 
__out.text("<li>");
__out.expr(( it ));
__out.text("</li>");
 } 
__out.expr(( raw("<b>ok</b>") ));
__out.text("\n");
}
function raw(v) { return { __goxRaw: String(v) }; }
`

func TestGojaRendersCompiledPageInLayout(t *testing.T) {
	doc := MustParse("pages/stats.gox", []byte(strings.Replace(tsPage, "script: ts\n", "script: ts\nlayout: main\n", 1)))
	layout := MustParse("layouts/main.gox", []byte("<main data-site=\"{{ site }}\">{{ Content() }}</main>"))
	scr := NewScriggo(ScriggoOptions{Layouts: map[string]*Document{"main": layout}, Globals: map[string]any{"site": (*string)(nil)}})
	g := NewGoja(GojaOptions{Layouts: scr, CompiledJS: func(d *Document) ([]byte, error) {
		return []byte(CompiledJSHeader(d) + jsFor), nil
	}})
	tmpl, err := g.Compile(doc)
	require.NoError(t, err)
	for i := 0; i < 3; i++ { // VMs are pooled and reused
		var out bytes.Buffer
		require.NoError(t, tmpl.Render(context.Background(), &out, map[string]any{
			"title": "hi <x>", "items": []string{"a", "b&c"}, "site": "demo",
		}))
		assert.Equal(t, "<main data-site=\"demo\">\n<h1>HI &lt;X&gt;</h1>\n<li>a</li><li>b&amp;c</li><b>ok</b>\n</main>", out.String())
	}

	var out bytes.Buffer
	err = tmpl.Render(context.Background(), &out, map[string]any{"title": "x", "site": "s"})
	assert.ErrorContains(t, err, "rendering pages/stats.gox", "a JS exception is an error")
}

func TestGojaRefusesMissingOrStaleJS(t *testing.T) {
	doc := MustParse("pages/stats.gox", []byte(tsPage))
	_, err := NewGoja(GojaOptions{CompiledJS: func(*Document) ([]byte, error) { return nil, fs.ErrNotExist }}).Compile(doc)
	assert.ErrorIs(t, err, ErrTSNotCompiled)
	assert.True(t, errors.Is(err, ErrTSNotCompiled))

	_, err = NewGoja(GojaOptions{CompiledJS: func(*Document) ([]byte, error) {
		return []byte("// garmi:gox-sha256=old\n" + jsFor), nil
	}}).Compile(doc)
	assert.ErrorContains(t, err, "stale")

	_, err = NewGoja(GojaOptions{}).Compile(MustParse("g.gox", []byte("<p></p>")))
	assert.ErrorContains(t, err, "script: go")
}
