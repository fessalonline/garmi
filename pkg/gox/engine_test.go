package gox

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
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

func scriggoEngine(t *testing.T) *Scriggo {
	return NewScriggo(ScriggoOptions{
		Layouts: map[string]*Document{"main": parseFile(t, "testdata/scriggo/layouts/main.gox")},
		Globals: map[string]any{
			"title": (*string)(nil),
			"users": (*[]User)(nil),
			"query": (*string)(nil),
		},
	})
}

func TestScriggoGolden(t *testing.T) {
	vars := map[string]any{
		"title": `Users <script>alert("x")</script>`,
		"users": []User{{1, "Ada", true}, {2, "Bob & Co", false}},
		"query": `a b&c="d"`,
	}
	pages, err := filepath.Glob("testdata/scriggo/pages/*.gox")
	require.NoError(t, err)
	require.NotEmpty(t, pages)
	engine := scriggoEngine(t)
	for _, p := range pages {
		t.Run(filepath.Base(p), func(t *testing.T) {
			tmpl, err := engine.Compile(parseFile(t, p))
			require.NoError(t, err)
			var out bytes.Buffer
			require.NoError(t, tmpl.Render(context.Background(), &out, vars))
			golden(t, strings.TrimSuffix(p, ".gox")+".golden.html", out.Bytes())
		})
	}
}

func TestScriggoEscapes(t *testing.T) {
	tmpl, err := scriggoEngine(t).Compile(parseFile(t, "testdata/scriggo/pages/users.gox"))
	require.NoError(t, err)
	var out bytes.Buffer
	require.NoError(t, tmpl.Render(context.Background(), &out, map[string]any{
		"title": `<script>`, "users": []User{}, "query": "x",
	}))
	assert.NotContains(t, out.String(), "<script>")
	assert.Contains(t, out.String(), "&lt;script&gt;")
	assert.Contains(t, out.String(), "No users.")
}

func TestScriggoErrorMapsToGoxPosition(t *testing.T) {
	src := "---\nlayout: main\n---\n<p>ok</p>\n<p>{{ missing }}</p>\n"
	doc, err := Parse("pages/bad.gox", []byte(src))
	require.NoError(t, err)
	_, err = scriggoEngine(t).Compile(doc)
	require.Error(t, err)
	var ge *Error
	require.ErrorAs(t, err, &ge)
	assert.Equal(t, "pages/bad.gox", ge.File)
	assert.Equal(t, 5, ge.Line)
	assert.Equal(t, 7, ge.Col)
	assert.Contains(t, ge.Msg, "undefined: missing")

	// Error on the first body line is shifted back past the layout wrapper.
	doc, err = Parse("pages/bad.gox", []byte("---\nlayout: main\n---\n{{ nope }}"))
	require.NoError(t, err)
	_, err = scriggoEngine(t).Compile(doc)
	require.ErrorAs(t, err, &ge)
	assert.Equal(t, 4, ge.Line)
	assert.Equal(t, 4, ge.Col)
}

func TestScriggoRejections(t *testing.T) {
	e := scriggoEngine(t)
	_, err := e.Compile(MustParse("a.gox", []byte("---\nlayout: nope\n---\nx")))
	assert.ErrorContains(t, err, `unknown layout "nope"`)

	_, err = e.Compile(MustParse("a.gox", []byte("---\nengine: templ\n---\nx")))
	assert.ErrorIs(t, err, ErrEngineMismatch)

	_, err = e.Compile(MustParse("a.gox", []byte("---\nscript: ts\n---\nx")))
	assert.ErrorIs(t, err, ErrScriptMismatch)

	tmpl, err := e.Compile(MustParse("a.gox", []byte("{{ title }}")))
	require.NoError(t, err)
	err = tmpl.Render(context.Background(), &bytes.Buffer{}, map[string]any{"title": 42})
	assert.ErrorContains(t, err, "rendering a.gox", "bad var type is an error, not a panic")
}

func TestCodegenGolden(t *testing.T) {
	cases := []struct {
		file   string
		engine Engine
		ext    string
	}{
		{"testdata/codegen/user-list.gox", NewQuicktemplate(), ".qtpl"},
		{"testdata/codegen/profile.gox", NewTempl("pages"), ".templ"},
	}
	for _, c := range cases {
		t.Run(filepath.Base(c.file), func(t *testing.T) {
			tmpl, err := c.engine.Compile(parseFile(t, c.file))
			require.NoError(t, err)
			ct := tmpl.(*CodegenTemplate)
			golden(t, strings.TrimSuffix(c.file, ".gox")+c.ext+".golden", ct.Source)
			assert.ErrorIs(t, ct.Render(context.Background(), &bytes.Buffer{}, nil), ErrRequiresCodegen)
		})
	}
}

func TestCodegenNames(t *testing.T) {
	tmpl, err := NewQuicktemplate().Compile(parseFile(t, "testdata/codegen/user-list.gox"))
	require.NoError(t, err)
	ct := tmpl.(*CodegenTemplate)
	assert.Equal(t, "UserList", ct.FuncName)
	assert.Equal(t, "userList.qtpl", ct.FileName)

	assert.Equal(t, "Index", ComponentName("pages/index.gox"))
	assert.Equal(t, "Page404", ComponentName("404.gox"))
	assert.Equal(t, "UserEdit", ComponentName(`admin\user_edit.gox`), "base name only")
}

func TestCodegenErrors(t *testing.T) {
	qt, tp := NewQuicktemplate(), NewTempl("pages")
	tests := []struct {
		name   string
		engine Engine
		src    string
		want   string
	}{
		{"scriggo-only", qt, "---\nengine: quicktemplate\n---\n{% macro X %}{% end %}", "a.gox:4:1: gox: unsupported construct: `macro` is Scriggo-only"},
		{"for in", qt, "---\nengine: quicktemplate\n---\n{% for u in xs %}{% end %}", "`for … in …` is Scriggo-only"},
		{"stray end", qt, "---\nengine: quicktemplate\n---\n{% end %}", "end without an open block"},
		{"wrong end", qt, "---\nengine: quicktemplate\n---\n{% if x %}{% end for %}", "`end for` closes a if block"},
		{"unclosed", qt, "---\nengine: quicktemplate\n---\n{% for _, x := range y %}", "unclosed for block"},
		{"else outside if", qt, "---\nengine: quicktemplate\n---\n{% for _, x := range y %}{% else %}{% end %}", "else outside of if"},
		{"case outside switch", qt, "---\nengine: quicktemplate\n---\n{% case 1 %}", "case outside of switch"},
		{"layout", qt, "---\nengine: quicktemplate\nlayout: main\n---\nx", "composed by the ssr-build executor"},
		{"templ break", tp, "---\nengine: templ\n---\n{% for _, x := range y %}{% break %}{% end %}", "`break` cannot be expressed in templ"},
		{"mismatch", tp, "x", "engine mismatch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.engine.Compile(MustParse("a.gox", []byte(tt.src)))
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
	_, err := NewTempl("bad-pkg").Compile(MustParse("a.gox", []byte("---\nengine: templ\n---\nx")))
	assert.ErrorContains(t, err, "invalid package name")
}

func TestScriggoCheck(t *testing.T) {
	e := NewScriggo(ScriggoOptions{Layouts: map[string]*Document{"main": parseFile(t, "testdata/scriggo/layouts/main.gox")}})
	// Undeclared globals are fine for Check: type checking happens at startup.
	require.NoError(t, e.Check(parseFile(t, "testdata/scriggo/pages/users.gox")))

	err := e.Check(MustParse("pages/bad.gox", []byte("---\nlayout: main\n---\n<p>\n{% if x %}unclosed\n")))
	var ge *Error
	require.ErrorAs(t, err, &ge)
	assert.Equal(t, "pages/bad.gox", ge.File)
	assert.Contains(t, ge.Msg, "unexpected")

	assert.ErrorContains(t, e.Check(MustParse("a.gox", []byte("---\nlayout: gone\n---\nx"))), `unknown layout "gone"`)
}
