package gox

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

var update = flag.Bool("update", false, "rewrite golden files")

type User struct {
	ID    int
	Name  string
	Admin bool
}

func golden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *update {
		require.NoError(t, os.WriteFile(path, got, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run: go test ./pkg/gox -run Golden -update")
	assert.Equal(t, string(want), string(got), "golden mismatch for %s (review, then rerun with -update)", path)
}

func parseFile(t *testing.T, path string) *Document {
	t.Helper()
	src, err := os.ReadFile(path)
	require.NoError(t, err)
	doc, err := Parse(filepath.ToSlash(path), src)
	require.NoError(t, err)
	return doc
}

func htmlEngine(t *testing.T, extra map[string]any) *HTML {
	t.Helper()
	globals := map[string]any{
		"title":   (*string)(nil),
		"users":   (*[]User)(nil),
		"query":   (*string)(nil),
		"version": "1.2",
		"upper":   strings.ToUpper,
		"island":  (*func(string, any) (template.HTML, error))(nil),
	}
	for k, v := range extra {
		globals[k] = v
	}
	return NewHTML(HTMLOptions{
		Layouts: map[string]*Document{"main": parseFile(t, "testdata/html/layouts/main.gox")},
		Globals: globals,
	})
}

func render(t *testing.T, tmpl Template, vars map[string]any) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, tmpl.Render(context.Background(), &out, vars))
	return out.String()
}

// The golden files were written by the Scriggo engine before ADR 0009; the same pages in
// html/template syntax render the same bytes.
func TestHTMLGolden(t *testing.T) {
	vars := map[string]any{
		"title": `Users <script>alert("x")</script>`,
		"users": []User{{1, "Ada", true}, {2, "Bob & Co", false}},
		"query": `a b&c="d"`,
	}
	pages, err := filepath.Glob("testdata/html/pages/*.gox")
	require.NoError(t, err)
	require.NotEmpty(t, pages)
	engine := htmlEngine(t, nil)
	for _, p := range pages {
		t.Run(filepath.Base(p), func(t *testing.T) {
			tmpl, err := engine.Compile(parseFile(t, p))
			require.NoError(t, err)
			golden(t, strings.TrimSuffix(p, ".gox")+".golden.html", []byte(render(t, tmpl, vars)))
		})
	}
}

func TestHTMLEscapesAndDefaults(t *testing.T) {
	tmpl, err := htmlEngine(t, nil).Compile(parseFile(t, "testdata/html/pages/users.gox"))
	require.NoError(t, err)
	out := render(t, tmpl, map[string]any{"title": `<script>`})
	assert.NotContains(t, out, "<script>")
	assert.Contains(t, out, "&lt;script&gt;")
	assert.Contains(t, out, "No users.", "an unsupplied variable is its zero value")

	tmpl, err = htmlEngine(t, nil).Compile(MustParse("a.gox", []byte(`<a href="{{ .query }}">{{ .version }} {{ upper .query }}</a>`)))
	require.NoError(t, err)
	assert.Equal(t, `<a href="#ZgotmplZ">1.2 JAVASCRIPT:ALERT(1)</a>`, render(t, tmpl, map[string]any{"query": "javascript:alert(1)"}),
		"unsafe URL schemes are blocked; constants and functions are available")
}

func TestHTMLLayoutBlocksAndDefines(t *testing.T) {
	layout := MustParse("layouts/base.gox", []byte(`<title>{{ block "title" . }}Site{{ end }}</title>{{ Content }}`))
	e := NewHTML(HTMLOptions{Layouts: map[string]*Document{"base": layout}, Globals: map[string]any{"title": (*string)(nil)}})
	page := MustParse("pages/a.gox", []byte("---\nlayout: base\n---\n{{ define \"title\" }}{{ .title }} | Site{{ end }}<h1>{{ template \"row\" .title }}</h1>{{ define \"row\" }}[{{ . }}]{{ end }}"))
	tmpl, err := e.Compile(page)
	require.NoError(t, err)
	assert.Equal(t, "<title>A &amp; B | Site</title><h1>[A &amp; B]</h1>", render(t, tmpl, map[string]any{"title": "A & B"}))

	plain := MustParse("pages/b.gox", []byte("---\nlayout: base\n---\nb"))
	tmpl, err = e.Compile(plain)
	require.NoError(t, err)
	assert.Equal(t, "<title>Site</title>b", render(t, tmpl, nil), "the layout's block default")
}

func TestHTMLPerRenderFunctionsAreConcurrencySafe(t *testing.T) {
	e := htmlEngine(t, nil)
	page := MustParse("pages/i.gox", []byte(`{{ define "x" }}{{ island "c" . }}{{ end }}{{ island "c" .title }}{{ template "x" 7 }}`))
	tmpl, err := e.Compile(page)
	require.NoError(t, err)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			prefix := strconv.Itoa(i)
			island := func(name string, state any) (template.HTML, error) {
				return template.HTML(fmt.Sprintf("<%s-%s:%v>", prefix, name, state)), nil
			}
			for range 50 {
				out := render(t, tmpl, map[string]any{"island": island, "title": "t"})
				assert.Equal(t, fmt.Sprintf("<%[1]s-c:t><%[1]s-c:7>", prefix), out)
			}
		}()
	}
	wg.Wait()

	err = tmpl.Render(context.Background(), &bytes.Buffer{}, map[string]any{"title": "t"})
	assert.ErrorContains(t, err, "island was not supplied for this render")
	err = tmpl.Render(context.Background(), &bytes.Buffer{}, map[string]any{"island": func(string, any) (template.HTML, error) {
		return "", errors.New("boom")
	}})
	assert.ErrorContains(t, err, "boom")
}

func TestHTMLCompileLayout(t *testing.T) {
	lt, err := htmlEngine(t, nil).CompileLayout(parseFile(t, "testdata/html/layouts/main.gox"))
	require.NoError(t, err)
	out := render(t, lt, map[string]any{"title": "T", ContentVar: func() template.HTML { return "<p>page</p>" }})
	assert.Contains(t, out, "<title>T</title>")
	assert.Contains(t, out, "<main><p>page</p></main>")
}

func TestHTMLCompileErrors(t *testing.T) {
	type form struct {
		ID     int
		Errors map[string]string
	}
	extra := map[string]any{"form": (*form)(nil)}
	tests := []struct {
		name, src string
		line, col int
		msg       string
	}{
		{"unknown variable", "---\nlayout: main\n---\n<p>ok</p>\n<p>{{ .missing }}</p>\n", 5, 7, `undefined variable .missing: declare "missing"`},
		{"first body line", "---\nlayout: main\n---\n{{ .nope }}", 4, 4, "undefined variable .nope"},
		{"no frontmatter", "x {{ .nope }}", 1, 6, "undefined variable .nope"},
		{"unknown field", "{{ range .users }}{{ .Nmae }}{{ end }}", 1, 22, "Nmae undefined: . (type gox.User) has no field, method or key Nmae"},
		{"field of a field", "{{ .form.ID.X }}", 1, 9, ".form.ID.X undefined"},
		{"map key ok, bad chain", "{{ with index .form.Errors \"name\" }}{{ .Len }}{{ end }}", 1, 40, "has no field, method or key Len"},
		{"variable without dot", "<p>\n{{ title }}</p>", 2, 0, `function "title" not defined; "title" is a variable: write {{ .title }}`},
		{"function as variable", "{{ .upper }}", 1, 4, ".upper is a function, not a variable"},
		{"unknown template", "{{ template \"nav\" . }}", 1, 13, `template "nav" is not defined`},
		{"content in a page", "---\nlayout: main\n---\n{{ Content }}", 4, 4, "{{ Content }} is only for layouts"},
		{"content without layout", "---\nlayout: none\n---\n{{ Content }}", 4, 0, `function "Content" not defined; {{ Content }} is only for layouts`},
		{"range variable", "{{ range $i, $u := .users }}{{ $u.Nope }}{{ end }}", 1, 34, "$u.Nope undefined"},
		{"unclosed", "---\nlayout: main\n---\n<p>\n{{ if .title }}unclosed\n", 6, 0, "unexpected EOF"},
		{"escape context", "{{ if .title }}<a href=\"{{ end }}\">", 1, 7, "{{if}} branches end in different contexts"},
		{"unknown layout", "---\nlayout: nope\n---\nx", 1, 0, `unknown layout "nope"`},
		{"too many args", "<p>{{ upper .title .title }}</p>", 1, 7, "wrong number of args for upper: want 1 got 2"},
		{"piped too many", "{{ .title | upper .title }}", 1, 13, "wrong number of args for upper: want 1 got 2"},
		{"builtin arity", "{{ if lt .title }}x{{ end }}", 1, 7, "wrong number of args for lt: want 2 got 1"},
		{"variadic minimum", "{{ printf }}", 1, 4, "wrong number of args for printf: want at least 1 got 0"},
		{"per-render function", "{{ island \"c\" }}", 1, 4, "wrong number of args for island: want 2 got 1"},
		{"function as argument", "{{ len upper }}", 1, 8, "wrong number of args for upper: want 1 got 0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := Parse("pages/bad.gox", []byte(tt.src))
			require.NoError(t, err)
			_, err = htmlEngine(t, extra).Compile(doc)
			var ge *Error
			require.ErrorAs(t, err, &ge)
			assert.Equal(t, "pages/bad.gox", ge.File)
			assert.Contains(t, ge.Msg, tt.msg)
			assert.Equal(t, tt.line, ge.Line, ge.Error())
			if tt.col > 0 {
				assert.Equal(t, tt.col, ge.Col, ge.Error())
			}
		})
	}
}

func TestHTMLRejections(t *testing.T) {
	e := htmlEngine(t, nil)
	_, err := e.Compile(MustParse("a.gox", []byte("---\nscript: ts\n---\nx")))
	assert.ErrorIs(t, err, ErrScriptMismatch)

	_, err = NewHTML(HTMLOptions{Globals: map[string]any{"len": strings.ToUpper}}).Compile(MustParse("a.gox", []byte("x")))
	assert.ErrorContains(t, err, `global "len" has the name of a built-in`)
	_, err = NewHTML(HTMLOptions{Globals: map[string]any{"x": nil}}).Compile(MustParse("a.gox", []byte("x")))
	assert.ErrorContains(t, err, `global "x" is nil`)

	tmpl, err := e.Compile(MustParse("a.gox", []byte("{{ .title.Foo }}")))
	assert.Error(t, err, "string has no Foo")
	assert.Nil(t, tmpl)

	tmpl, err = e.Compile(MustParse("a.gox", []byte("{{ .title | upper | printf }}")))
	require.NoError(t, err, "a piped value is the last argument")
	assert.Equal(t, "X", render(t, tmpl, map[string]any{"title": "x"}))

	tmpl, err = e.Compile(MustParse("a.gox", []byte("{{ printf \"%d\" .title }}")))
	require.NoError(t, err)
	assert.Equal(t, "%!d(string=x)", render(t, tmpl, map[string]any{"title": "x"}))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.ErrorIs(t, tmpl.Render(ctx, &bytes.Buffer{}, nil), context.Canceled)
}

func TestHTMLCheck(t *testing.T) {
	e := NewHTML(HTMLOptions{Layouts: map[string]*Document{"main": parseFile(t, "testdata/html/layouts/main.gox")}})
	// Undeclared globals and functions are fine for Check: types are checked at startup.
	require.NoError(t, e.Check(parseFile(t, "testdata/html/pages/users.gox")))
	require.NoError(t, e.Check(MustParse("a.gox", []byte("{{ myFunc .x }}"))))

	err := e.Check(MustParse("pages/bad.gox", []byte("---\nlayout: main\n---\n<p>\n{{ if .x }}unclosed\n")))
	var ge *Error
	require.ErrorAs(t, err, &ge)
	assert.Equal(t, "pages/bad.gox", ge.File)
	assert.Equal(t, 6, ge.Line, "the end of the file")
	assert.Contains(t, ge.Msg, "unexpected EOF")

	assert.ErrorContains(t, e.Check(MustParse("a.gox", []byte("---\nlayout: gone\n---\nx"))), `unknown layout "gone"`)
	require.NoError(t, e.Check(MustParse("a.gox", []byte("---\nscript: ts\n---\n{% if (x) { %}{% } %}"))), "TypeScript pages are checked by tsc")
}
