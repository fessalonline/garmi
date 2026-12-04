package gox

import (
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestFrontmatterDefaultsWithoutBlock(t *testing.T) {
	fm, off, line, err := ParseFrontmatter("a.gox", []byte("<p>hi</p>\n"))
	require.NoError(t, err)
	assert.Equal(t, DefaultFrontmatter(), fm)
	assert.Equal(t, 0, off)
	assert.Equal(t, 1, line)
}

func TestFrontmatterFullAndBodyPosition(t *testing.T) {
	src := "---\nscript: ts\nengine: templ\nssr: false\nwasm: counter\nlayout: admin/base\nplatforms: [web, android]\n---\n<p>x</p>\n"
	fm, off, line, err := ParseFrontmatter("a.gox", []byte(src))
	require.NoError(t, err)
	assert.Equal(t, Frontmatter{
		Script:    ScriptTS,
		Engine:    EngineTempl,
		SSR:       false,
		WASM:      "counter",
		Layout:    "admin/base",
		Platforms: []Platform{PlatformWeb, PlatformAndroid},
	}, fm)
	assert.Equal(t, "<p>x</p>\n", src[off:])
	assert.Equal(t, 9, line)
}

func TestFrontmatterPartialKeepsDefaults(t *testing.T) {
	fm, _, _, err := ParseFrontmatter("a.gox", []byte("---\r\nlayout: main\r\n---\r\nbody"))
	require.NoError(t, err)
	want := DefaultFrontmatter()
	want.Layout = "main"
	assert.Equal(t, want, fm)

	fm, off, line, err := ParseFrontmatter("a.gox", []byte("---\n---\nbody"))
	require.NoError(t, err)
	assert.Equal(t, DefaultFrontmatter(), fm)
	assert.Equal(t, 8, off)
	assert.Equal(t, 3, line)
}

func TestFrontmatterErrors(t *testing.T) {
	tests := map[string]struct {
		src  string
		want string
	}{
		"unclosed":         {"---\nscript: go\n<p>", "a.gox:1:1: frontmatter opened with --- but never closed"},
		"bad script":       {"---\nscript: python\n---\n", "a.gox:2:9: script must be one of: go, ts"},
		"bad engine":       {"---\nssr: true\nengine: jet\n---\n", "a.gox:3:9: engine must be one of"},
		"ssr not bool":     {"---\nssr: \"yes\"\n---\n", "a.gox:2:6: ssr must be a boolean"},
		"wasm not ident":   {"---\nwasm: my-island\n---\n", `a.gox:2:7: wasm must be an island name (a Go identifier), got "my-island"`},
		"layout traversal": {"---\nlayout: ../x\n---\n", "a.gox:2:9: layout must be a name"},
		"bad platform":     {"---\nplatforms: [web, wii]\n---\n", `a.gox:2:18: unknown platform "wii"`},
		"dup platform":     {"---\nplatforms: [web, web]\n---\n", `platform "web" listed twice`},
		"empty platforms":  {"---\nplatforms: []\n---\n", "platforms must be a non-empty list"},
		"unknown key":      {"---\ntitle: x\n---\n", `a.gox:2:1: unknown frontmatter key "title"`},
		"duplicate key":    {"---\nssr: true\nssr: false\n---\n", `duplicate frontmatter key "ssr"`},
		"not a mapping":    {"---\n- a\n---\n", "frontmatter must be a YAML mapping"},
		"invalid yaml":     {"---\nssr: [\n---\n", "invalid frontmatter YAML"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, _, _, err := ParseFrontmatter("a.gox", []byte(tt.src))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
			var ge *Error
			assert.ErrorAs(t, err, &ge)
		})
	}
}

func TestFrontmatterSyntaxErrorPosition(t *testing.T) {
	_, _, _, err := ParseFrontmatter("a.gox", []byte("---\nssr: true\nlayout: &x main\n---\n"))
	assert.ErrorContains(t, err, "a.gox:3:9: invalid frontmatter YAML: anchors (&) are not supported")
}
