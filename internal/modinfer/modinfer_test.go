package modinfer

import (
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

var update = flag.Bool("update", false, "rewrite golden files")

const mod = "example.com/shop"

// pkg parses in-memory files ("name.go" -> source) as the package at rel.
func pkg(t *testing.T, rel string, files map[string]string) *Package {
	t.Helper()
	fset := token.NewFileSet()
	p := &Package{ImportPath: mod + "/" + rel, Rel: rel, Files: map[string]*ast.File{}, Fset: fset}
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

const usersSrc = `package users

// Service manages users.
//
//go:expose
type Service struct{}
`

const ordersSrc = `package orders

import (
	"log/slog"
	"net/http"

	"example.com/shop/users"
)

// Service is the orders service.
type Service struct {
	users *users.Service
	log   *slog.Logger
	Limit int
}

// OrdersController serves /orders.
type OrdersController struct{ svc *Service }

// Index lists orders.
//
//go:route GET /orders
func (c *OrdersController) Index(w http.ResponseWriter, r *http.Request) {}

// Store is a port.
type Store interface{ Save() error }

// NewStore returns the in-memory store.
//
//go:expose
func NewStore() Store { return nil }

// Clock is provided because of the directive.
//
//go:provide
type Clock struct{ Type string }
`

func TestInfer(t *testing.T) {
	users := pkg(t, "users", map[string]string{"service.go": usersSrc})
	orders := pkg(t, "orders", map[string]string{"orders.go": ordersSrc})
	mods, err := Infer([]*Package{users, orders})
	require.NoError(t, err)
	require.Contains(t, mods, mod+"/orders")
	m := mods[mod+"/orders"]

	assert.Equal(t, "orders", m.Name)
	assert.Equal(t, []string{"NewService", "NewStore", "NewClock"}, m.Providers, "source order: types and functions by position")
	assert.Equal(t, []string{"NewOrdersController"}, m.Controllers)
	assert.Equal(t, []string{"NewStore"}, m.Exports)
	assert.Equal(t, []Import{{Path: mod + "/users", Alias: "users", Symbol: "Module"}}, m.Imports)
	require.Len(t, m.Ctors, 3)
	assert.Equal(t, []Param{{"users", "users", "*users.Service"}, {"log", "log", "*slog.Logger"}, {"limit", "Limit", "int"}}, m.Ctors[0].Params)
	assert.Equal(t, []Param{{"Type", "Type", "string"}}, m.Ctors[2].Params, "a lower-cased keyword keeps the field name")
	assert.Equal(t, []string{"NewService"}, mods[mod+"/users"].Exports, "//go:expose on a type")

	for name, got := range map[string]func(*Module) ([]byte, error){"module_gen.go": RenderModule, "new_gen.go": RenderConstructors} {
		t.Run(name, func(t *testing.T) {
			b, err := got(m)
			require.NoError(t, err)
			golden(t, "orders_"+name+".golden", b)
		})
	}
}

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

func TestHandWrittenWins(t *testing.T) {
	files := map[string]string{
		"module.go": `package billing

import "github.com/fessalonline/garmi/pkg/modkit"

var Mod = modkit.ModuleDef{Name: "billing"}
`,
		"service.go":    "package billing\n\ntype Service struct{}\n",
		"module_gen.go": "package billing\n\nvar Stale = 1\n",
	}
	p := pkg(t, "billing", files)
	sym, fn, ok := HandWritten(p)
	assert.True(t, ok)
	assert.Equal(t, "Mod", sym)
	assert.False(t, fn)
	assert.False(t, IsFeature(p))

	caller := pkg(t, "shop", map[string]string{"s.go": "package shop\n\nimport \"example.com/shop/billing\"\n\ntype Service struct{ b *billing.Service }\n"})
	mods, err := Infer([]*Package{p, caller})
	require.NoError(t, err)
	assert.NotContains(t, mods, mod+"/billing")
	assert.Equal(t, []Import{{Path: mod + "/billing", Alias: "billing", Symbol: "Mod"}}, mods[mod+"/shop"].Imports)

	fnMod := pkg(t, "legacy", map[string]string{"m.go": `package legacy

import mk "github.com/fessalonline/garmi/pkg/modkit"

func Module() mk.ModuleDef { return mk.ModuleDef{Name: "legacy"} }
`})
	sym, fn, ok = HandWritten(fnMod)
	assert.True(t, ok)
	assert.Equal(t, "Module", sym)
	assert.True(t, fn)
}

func TestIsFeature(t *testing.T) {
	svc := map[string]string{"s.go": "package x\n\ntype Service struct{}\n"}
	tests := []struct {
		name  string
		rel   string
		files map[string]string
		want  bool
	}{
		{"service type", "x", svc, true},
		{"exported New func", "x", map[string]string{"s.go": "package x\n\ntype T struct{}\n\nfunc NewT() *T { return nil }\n"}, true},
		{"controller", "x", map[string]string{"c.go": "package x\n\ntype C struct{}\n\n//go:route GET /\nfunc (c *C) Get() {}\n"}, true},
		{"provide directive", "x", map[string]string{"c.go": "package x\n\n//go:provide\ntype Clock struct{}\n"}, true},
		{"plain helpers", "x", map[string]string{"h.go": "package x\n\nfunc Add(a, b int) int { return a + b }\n"}, false},
		{"nested package", "x/y", svc, false},
		{"project root", ".", svc, false},
		{"package main", "tool", map[string]string{"m.go": "package main\n\ntype Service struct{}\n"}, false},
		{"only generated files", "x", map[string]string{"new_gen.go": "package x\n\nfunc NewT() int { return 0 }\n"}, false},
	}
	for _, r := range Reserved {
		tests = append(tests, struct {
			name  string
			rel   string
			files map[string]string
			want  bool
		}{"reserved " + r, r, svc, false})
	}
	tests = append(tests, struct {
		name  string
		rel   string
		files map[string]string
		want  bool
	}{"dot dir", ".hidden", svc, false}, struct {
		name  string
		rel   string
		files map[string]string
		want  bool
	}{"underscore dir", "_old", svc, false})
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, IsFeature(pkg(t, tc.rel, tc.files)))
		})
	}
}

func TestInferErrors(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"Module identifier taken", "package x\n\ntype Service struct{}\n\nvar Module = 1\n", "declares an identifier named Module"},
		{"helper returns string", "package x\n\nfunc NewID() string { return \"\" }\n", "NewID (x.go:3) returns string"},
		{"helper returns nothing", "package x\n\nfunc NewThing() {}\n", "must return T or (T, error)"},
		{"generic provider", "package x\n\ntype T[V any] struct{}\n\nfunc NewT[V any]() *T[V] { return nil }\n", "has type parameters"},
		{"expose controller type", "package x\n\n//go:expose\ntype C struct{}\n\n//go:route GET /\nfunc (c *C) Get() {}\n", "C is a controller and cannot be exposed"},
		{"expose controller ctor", "package x\n\ntype C struct{}\n\n//go:expose\nfunc NewC() *C { return nil }\n\n//go:route GET /\nfunc (c *C) Get() {}\n", "returns controller C"},
		{"expose without provider", "package x\n\ntype Service struct{}\n\n//go:expose\ntype Thing struct{}\n", "no provider returns Thing"},
		{"provide unexported", "package x\n\ntype Service struct{}\n\n//go:provide\ntype clock struct{}\n", "//go:provide on unexported type clock"},
		{"controller with embedded field", "package x\n\ntype Base struct{}\n\ntype C struct{ Base }\n\n//go:route GET /\nfunc (c *C) Get() {}\n", "controller C: it has an embedded field"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Infer([]*Package{pkg(t, "x", map[string]string{"x.go": tc.src})})
			require.Error(t, err)
			assert.ErrorContains(t, err, tc.want)
			assert.ErrorContains(t, err, "write a module.go")
		})
	}
}

func TestSkippedTypesWarn(t *testing.T) {
	src := "package x\n\ntype Base struct{}\n\ntype Service struct {\n\tBase\n}\n\ntype FuncService struct{ fn func() }\n\nfunc NewBase() *Base { return nil }\n"
	mods, err := Infer([]*Package{pkg(t, "x", map[string]string{"x.go": src})})
	require.NoError(t, err)
	m := mods[mod+"/x"]
	assert.Empty(t, m.Ctors)
	assert.Equal(t, []string{"NewBase"}, m.Providers)
	require.Len(t, m.Warnings, 2)
	assert.Contains(t, m.Warnings[0], "Service: it has an embedded field; write NewService by hand")
	assert.Contains(t, m.Warnings[1], "FuncService: field fn has a function type")
}

func TestHandWrittenConstructorWins(t *testing.T) {
	src := "package x\n\ntype Service struct{ n int }\n\n// NewService validates n.\nfunc NewService() (*Service, error) { return &Service{n: 1}, nil }\n"
	mods, err := Infer([]*Package{pkg(t, "x", map[string]string{"x.go": src})})
	require.NoError(t, err)
	m := mods[mod+"/x"]
	assert.Empty(t, m.Ctors)
	b, err := RenderConstructors(m)
	require.NoError(t, err)
	assert.Nil(t, b, "no new_gen.go")
	assert.Equal(t, []string{"NewService"}, m.Providers)
}

func TestImportAliases(t *testing.T) {
	a := pkg(t, "a", map[string]string{"s.go": "package util\n\ntype Service struct{}\n"})
	b := pkg(t, "b", map[string]string{"s.go": "package util\n\ntype Service struct{}\n"})
	mk := pkg(t, "modkit", map[string]string{"s.go": "package modkit\n\ntype Service struct{}\n"})
	c := pkg(t, "c", map[string]string{"s.go": `package c

import (
	ua "example.com/shop/a"
	ub "example.com/shop/b"
	"example.com/shop/modkit"
)

type Service struct {
	a *ua.Service
	b *ub.Service
	m *modkit.Service
}
`})
	mods, err := Infer([]*Package{a, b, mk, c})
	require.NoError(t, err)
	var aliases []string
	for _, imp := range mods[mod+"/c"].Imports {
		aliases = append(aliases, imp.Alias)
	}
	assert.Equal(t, []string{"util", "util2", "modkit2"}, aliases)
	src, err := RenderModule(mods[mod+"/c"])
	require.NoError(t, err)
	assert.Contains(t, string(src), "[]modkit.Module{util.Module, util2.Module, modkit2.Module}")
	assert.True(t, strings.HasPrefix(string(src), Header))
}

func TestReasons(t *testing.T) {
	users := pkg(t, "users", map[string]string{"service.go": usersSrc})
	orders := pkg(t, "orders", map[string]string{"orders.go": ordersSrc})
	mods, err := Infer([]*Package{users, orders})
	require.NoError(t, err)
	r := strings.Join(mods[mod+"/orders"].Reasons, "\n")
	for _, want := range []string{
		"constructor NewOrdersController is generated in new_gen.go: OrdersController declares none and it is a controller (//go:route)",
		"constructor NewClock is generated in new_gen.go: Clock declares none and it has //go:provide",
		"controller NewOrdersController: returns OrdersController",
		"provider NewStore: exported New* function in orders.go",
		"export NewStore: //go:expose on the function",
		"import example.com/shop/users: orders.go imports it in Go",
	} {
		assert.Contains(t, r, want)
	}
}
