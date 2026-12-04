package propsgen

import (
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"

	"github.com/fessalonline/garmi/internal/modinfer"
)

var update = flag.Bool("update", false, "rewrite golden files")

const mod = "example.com/web"

func pkg(t *testing.T, rel string, files map[string]string) *modinfer.Package {
	t.Helper()
	fset := token.NewFileSet()
	p := &modinfer.Package{ImportPath: mod + "/" + rel, Rel: rel, Files: map[string]*ast.File{}, Fset: fset}
	if rel == "." {
		p.ImportPath = mod
	}
	for name, src := range files {
		f, err := parser.ParseFile(fset, path.Join(rel, name), src, parser.ParseComments|parser.SkipObjectResolution)
		require.NoError(t, err, name)
		p.Files[name] = f
		p.Name = f.Name.Name
	}
	return p
}

func project(t *testing.T, ts ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range ts {
		abs := filepath.Join(dir, filepath.FromSlash(f))
		require.NoError(t, os.MkdirAll(filepath.Dir(abs), 0o755))
		require.NoError(t, os.WriteFile(abs, []byte("// template\n"), 0o644))
	}
	return dir
}

const siteSrc = `package web

import "strings"

var Globals = map[string]any{
	"title":   (*string)(nil),
	"path":    (*string)(nil),
	"upper":   strings.ToUpper,
	"version": "1.0",
}
`

const productsSrc = `package products

import (
	"encoding/json"
	"time"

	"github.com/fessalonline/garmi/pkg/mvc"

	"example.com/web/money"
)

type Base struct {
	ID      int64     ` + "`json:\"id\"`" + `
	Created time.Time ` + "`json:\"created\"`" + `
}

type Status string

type Code int

func (c Code) MarshalText() ([]byte, error) { return nil, nil }

type Product struct {
	Base
	Name     string            ` + "`json:\"name\"`" + `
	Price    money.Amount      ` + "`json:\"price\"`" + `
	Tags     []string          ` + "`json:\"tags,omitempty\"`" + `
	Status   Status
	Code     Code
	Parent   *Product          ` + "`json:\"parent\"`" + `
	Attrs    map[string]any
	Photo    []byte
	Count    int64             ` + "`json:\",string\"`" + `
	Extra    json.RawMessage
	Dims     struct{ W, H float64 }
	internal string
	Skipped  string            ` + "`json:\"-\"`" + `
}

type Form struct {
	ID     int64
	Name   string
	Errors map[string]string
}

var Views = mvc.ViewSet{
	Dir: "products",
	Vars: map[string]any{
		"product":  (*Product)(nil),
		"products": (*[]Product)(nil),
		"form":     (*Form)(nil),
	},
}
`

const moneySrc = `package money

type Amount struct {
	Cents    int64  ` + "`json:\"cents\"`" + `
	Currency string ` + "`json:\"currency\"`" + `
}
`

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if *update {
		require.NoError(t, os.MkdirAll("testdata", 0o755))
		require.NoError(t, os.WriteFile(p, got, 0o644))
	}
	want, err := os.ReadFile(p)
	require.NoError(t, err, "run go test -update to create it")
	assert.Equal(t, string(want), string(got))
}

func TestGenerate(t *testing.T) {
	pkgs := []*modinfer.Package{
		pkg(t, ".", map[string]string{"site.go": siteSrc}),
		pkg(t, "products", map[string]string{"views.go": productsSrc}),
		pkg(t, "money", map[string]string{"money.go": moneySrc}),
	}
	dir := project(t, "pages/index.ts", "views/products/show.ts", "views/products/edit-form.ts", "views/products/index.gox")
	out, err := Generate(dir, mod, pkgs)
	require.NoError(t, err)
	require.Len(t, out, 2)
	golden(t, "pages.props.gen.ts", out["pages/props.gen.ts"])
	golden(t, "products.props.gen.ts", out["views/products/props.gen.ts"])

	// No .ts templates: nothing to generate.
	out, err = Generate(project(t, "pages/index.gox", "views/products/show.gox"), mod, pkgs)
	require.NoError(t, err)
	assert.Empty(t, out)

	// A layout alone needs the page types.
	out, err = Generate(project(t, "layouts/main.ts"), mod, pkgs)
	require.NoError(t, err)
	assert.Contains(t, out, "pages/props.gen.ts")

	existing, err := Existing(project(t, "pages/props.gen.ts", "views/x/props.gen.ts", "views/x/y.ts"))
	require.NoError(t, err)
	assert.Equal(t, []string{"pages/props.gen.ts", "views/x/props.gen.ts"}, existing)
}

func TestGenerateErrors(t *testing.T) {
	tests := []struct {
		name, typ, err string
	}{
		{"MarshalJSON", "type T struct{ A Custom }\ntype Custom struct{}\nfunc (Custom) MarshalJSON() ([]byte, error) { return nil, nil }",
			`products.Views "v" (products.T).A: products.Custom has a MarshalJSON method`},
		{"channel", "type T struct{ C chan int }", `products.Views "v" (products.T).C: channels and functions do not encode as JSON`},
		{"func", "type T struct{ F func() }", `channels and functions do not encode as JSON`},
		{"complex", "type T struct{ Z complex128 }", `complex128 values do not encode as JSON`},
		{"outside the project", "import \"database/sql\"\ntype T struct{ N sql.NullString }", `sql.NullString is outside the project`},
		{"generic", "type G[X any] struct{ V X }\ntype T struct{ G G[int] }", `generic types are not supported`},
		{"bad map key", "type T struct{ M map[bool]int }", `map keys must be strings or integers`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src := "package products\n\n" + tc.typ + "\n\nvar Views = mvc.ViewSet{Dir: \"products\", Vars: map[string]any{\"v\": (*T)(nil)}}\n"
			src = "package products\n\nimport \"github.com/fessalonline/garmi/pkg/mvc\"\n" + src[len("package products\n"):]
			_, err := Generate(project(t, "views/products/show.ts"), mod, []*modinfer.Package{pkg(t, "products", map[string]string{"views.go": src})})
			assert.ErrorContains(t, err, tc.err)
		})
	}
}
