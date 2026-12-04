package gox

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"testing/fstest"
	"time"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

// tsFixture is a compiled tree: sources (as the app's files) and the
// CommonJS modules tsc would emit for them.
func tsFixture(t *testing.T, sources map[string]string, js map[string]string) (fstest.MapFS, *TSEngine) {
	t.Helper()
	compiled := fstest.MapFS{}
	man := TSManifest{Compiler: "test", Sources: map[string]string{}}
	for name, src := range sources {
		man.Sources[name] = TSHash([]byte(src))
	}
	for name, code := range js {
		compiled[name] = &fstest.MapFile{Data: []byte(code)}
	}
	b, err := json.Marshal(man)
	require.NoError(t, err)
	compiled[TSManifestFile] = &fstest.MapFile{Data: b}
	return compiled, NewTSEngine(compiled)
}

func renderTS(t *testing.T, e *TSEngine, name, src string, vars map[string]any) (string, error) {
	t.Helper()
	d, err := e.Parse(name, []byte(src))
	if err != nil {
		return "", err
	}
	tmpl, err := e.Compile(d)
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	err = tmpl.Render(context.Background(), &out, vars)
	return out.String(), err
}

func TestTSTemplateEscaping(t *testing.T) {
	tests := []struct {
		name, body, want string
		vars             map[string]any
	}{
		{"text", "g.html`<p>${p.s}</p>`", `<p>&lt;b&gt;&amp;</p>`, map[string]any{"s": "<b>&"}},
		{"attribute quotes", "g.html`<a title=\"${p.s}\">`", `<a title="&#34;x&#39;">`, map[string]any{"s": `"x'`}},
		{"nested", "g.html`<ul>${g.html`<li>${p.s}</li>`}</ul>`", `<ul><li>&lt;i&gt;</li></ul>`, map[string]any{"s": "<i>"}},
		{"array", "g.html`${p.xs.map(function(x){ return g.html`<i>${x}</i>`; })}`", `<i>1</i><i>&lt;</i>`, map[string]any{"xs": []any{1, "<"}}},
		{"array of strings escapes", "g.html`${p.xs}`", `&lt;a&gt;b`, map[string]any{"xs": []string{"<a>", "b"}}},
		{"null and undefined", "g.html`[${null}${undefined}${p.missing}]`", `[]`, nil},
		{"raw", "g.html`${g.raw(p.s)}`", `<b>ok</b>`, map[string]any{"s": "<b>ok</b>"}},
		{"json cannot fake SafeHTML", "g.html`${p.o}`", `[object Object]`, map[string]any{"o": map[string]string{"__html": "<script>"}}},
		{"url ok", "g.html`${g.url(p.u)}`", `https://x.test/?a=1&amp;b=2`, map[string]any{"u": "https://x.test/?a=1&b=2"}},
		{"url relative", "g.html`${g.url(p.u)}`", `/about`, map[string]any{"u": "/about"}},
		{"url javascript", "g.html`${g.url(p.u)}`", `#`, map[string]any{"u": "java\tscript:alert(1)"}},
		{"url data", "g.html`${g.url(p.u)}`", `#`, map[string]any{"u": " DATA:text/html,x"}},
		{"url mailto", "g.html`${g.url(p.u)}`", `mailto:a@b.test`, map[string]any{"u": "mailto:a@b.test"}},
		{"json tags and time", "g.html`${p.item.id}/${p.item.when}`", `7/2026-12-04T00:00:00Z`,
			map[string]any{"item": struct {
				ID   int       `json:"id"`
				When time.Time `json:"when"`
			}{7, time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)}}},
		{"functions are left out", "g.html`${typeof p.island}`", `undefined`, map[string]any{"island": func() {}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src := "// " + tc.name
			js := `var g = require("garmi"); exports.default = function (p) { return ` + tc.body + `; };`
			_, e := tsFixture(t, map[string]string{"pages/x.ts": src}, map[string]string{"pages/x.js": js})
			got, err := renderTS(t, e, "pages/x.ts", src, tc.vars)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestTSTemplateModules(t *testing.T) {
	sources := map[string]string{"pages/a.ts": "a", "pages/bad.ts": "bad", "pages/str.ts": "str", "pages/none.ts": "none"}
	_, e := tsFixture(t, sources, map[string]string{
		"pages/a.js":   `var g = require("garmi"); var f = require("../lib/fmt"); exports.default = function (p) { return g.html` + "`${f.shout(p.s)}`" + `; };`,
		"lib/fmt.js":   `exports.shout = function (s) { return s.toUpperCase(); };`,
		"pages/bad.js": `var lodash = require("lodash"); exports.default = function () {};`,
		"pages/str.js": `exports.default = function () { return "<p>"; };`,
	})
	got, err := renderTS(t, e, "pages/a.ts", "a", map[string]any{"s": "hi"})
	require.NoError(t, err)
	assert.Equal(t, "HI", got)

	_, err = renderTS(t, e, "pages/bad.ts", "bad", nil)
	assert.ErrorContains(t, err, `cannot import "lodash": .ts templates import only "garmi" and relative paths`)

	_, err = renderTS(t, e, "pages/str.ts", "str", nil)
	assert.ErrorContains(t, err, "must return html`…`")

	_, err = renderTS(t, e, "pages/none.ts", "none", nil)
	assert.ErrorIs(t, err, ErrTSNotCompiled, "listed but not compiled")
}

func TestTSTemplateStaleness(t *testing.T) {
	_, e := tsFixture(t, map[string]string{"pages/x.ts": "old"}, map[string]string{"pages/x.js": `exports.default = function () {};`})
	_, err := e.Parse("pages/x.ts", []byte("new"))
	assert.ErrorIs(t, err, ErrTSNotCompiled)
	assert.ErrorContains(t, err, "stale")
	_, err = e.Parse("pages/y.ts", []byte("y"))
	assert.ErrorIs(t, err, ErrTSNotCompiled)
	_, err = NewTSEngine(nil).Parse("pages/x.ts", []byte("old"))
	assert.ErrorIs(t, err, ErrTSNotCompiled)
	_, err = NewTSEngine(fstest.MapFS{}).Parse("pages/x.ts", []byte("old"))
	assert.ErrorIs(t, err, ErrTSNotCompiled, "no manifest")
}

func TestTSTemplatePageOptions(t *testing.T) {
	tests := []struct {
		name, page string
		check      func(t *testing.T, fm Frontmatter)
		err        string
	}{
		{"none", ``, func(t *testing.T, fm Frontmatter) {
			assert.Equal(t, []Platform{PlatformWeb}, fm.Platforms)
			assert.Equal(t, ScriptTS, fm.Script)
		}, ""},
		{"layout and platforms", `exports.page = { layout: "admin/base", platforms: ["web", "ios"], ssr: false };`, func(t *testing.T, fm Frontmatter) {
			assert.Equal(t, "admin/base", fm.Layout)
			assert.Equal(t, []Platform{PlatformWeb, PlatformIOS}, fm.Platforms)
			assert.False(t, fm.SSR)
		}, ""},
		{"no layout", `exports.page = { layout: "none" };`, func(t *testing.T, fm Frontmatter) { assert.True(t, fm.NoLayout) }, ""},
		{"unknown key", `exports.page = { title: "x" };`, nil, `unknown frontmatter key "title"`},
		{"bad platform", `exports.page = { platforms: ["tv"] };`, nil, `unknown platform "tv"`},
		{"script", `exports.page = { script: "go" };`, nil, `"script" is not an option of a .ts template`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, e := tsFixture(t, map[string]string{"pages/x.ts": "src"}, map[string]string{"pages/x.js": tc.page + `exports.default = function () {};`})
			d, err := e.Parse("pages/x.ts", []byte("src"))
			if tc.err != "" {
				assert.ErrorContains(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			tc.check(t, d.Frontmatter)
		})
	}
}

func TestTSLayouts(t *testing.T) {
	sources := map[string]string{"pages/p.ts": "p", "layouts/l.ts": "l"}
	_, e := tsFixture(t, sources, map[string]string{
		"pages/p.js":   `var g = require("garmi"); exports.default = function (p) { return g.html` + "`<p>${p.s}</p>`" + `; };`,
		"layouts/l.js": `var g = require("garmi"); exports.default = function (p, c) { return g.html` + "`<main title=\"${p.s}\">${c}</main>`" + `; };`,
	})
	pd, err := e.Parse("pages/p.ts", []byte("p"))
	require.NoError(t, err)
	page, err := e.Compile(pd)
	require.NoError(t, err)
	ld, err := e.Parse("layouts/l.ts", []byte("l"))
	require.NoError(t, err)
	layout, err := e.Compile(ld)
	require.NoError(t, err)

	vars := map[string]any{"s": "<x>"}
	var out bytes.Buffer
	require.NoError(t, WithLayout(page, layout).Render(context.Background(), &out, vars))
	assert.Equal(t, `<main title="&lt;x&gt;"><p>&lt;x&gt;</p></main>`, out.String())

	// A .ts page in a .gox layout.
	scriggo := NewScriggo(ScriggoOptions{Globals: map[string]any{"s": (*string)(nil)}})
	gl, err := scriggo.CompileLayout(MustParse("layouts/g.gox", []byte("<body>{{ Content() }}|{{ s }}</body>")))
	require.NoError(t, err)
	out.Reset()
	require.NoError(t, WithLayout(page, ScriggoLayout(gl)).Render(context.Background(), &out, vars))
	assert.Equal(t, `<body><p>&lt;x&gt;</p>|&lt;x&gt;</body>`, out.String())
}

func TestTSTemplateInterrupt(t *testing.T) {
	_, e := tsFixture(t, map[string]string{"pages/x.ts": "x"}, map[string]string{"pages/x.js": `exports.default = function () { for (;;) {} };`})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	d, err := e.Parse("pages/x.ts", []byte("x"))
	require.NoError(t, err)
	tmpl, err := e.Compile(d)
	require.NoError(t, err)
	err = tmpl.Render(ctx, &bytes.Buffer{}, nil)
	assert.ErrorContains(t, err, "context deadline exceeded")
}

func TestIsTSTemplate(t *testing.T) {
	for name, want := range map[string]bool{"pages/a.ts": true, "views/x/props.gen.ts": false, "x.d.ts": false, "a.gox": false} {
		assert.Equal(t, want, IsTSTemplate(name), name)
	}
	assert.Equal(t, "users/[id]", TSTemplateName("users/[id].ts"))
}
