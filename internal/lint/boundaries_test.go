package lint

import (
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

	"github.com/fessalonline/garmi/internal/modinfer"
	"github.com/fessalonline/garmi/internal/propsgen"
	"github.com/fessalonline/garmi/internal/workspace"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}
	return root
}

// base is a clean workspace: users (feature with an implementation
// subpackage), orders (feature importing users), a platform package and a
// composition root.
func base() map[string]string {
	return map[string]string{
		"garmi.yaml":            "version: 1\ndiscovery: [\"apps/*\"]\n",
		"go.work":               "go 1.24\nuse ./apps/api\n",
		"apps/api/project.yaml": "name: api\nkind: app\n",
		"apps/api/go.mod":       "module ex/api\n\ngo 1.24\n",
		"apps/api/users/module.go": `package users

import "github.com/fessalonline/garmi/pkg/modkit"

var Module = modkit.ModuleDef{
	Name:      "users",
	Providers: []any{NewRepository, NewService},
	Exports:   []any{NewService},
}
`,
		"apps/api/users/service.go": `package users

import (
	"context"

	"ex/api/users/sqlcdb"
)

type User struct{ ID int64 }

type Repository interface{ Get(ctx context.Context, id int64) (User, error) }

type Service struct{ repo Repository }

func NewService(r Repository) *Service { return &Service{repo: r} }

func (s *Service) Get(ctx context.Context, id int64) (User, error) { return s.repo.Get(ctx, id) }

func (s *Service) internalHelper() Repository { return s.repo }

type sqlRepo struct{ q *sqlcdb.Queries }

func NewRepository() Repository { return sqlRepo{} }

func (sqlRepo) Get(context.Context, int64) (User, error) { return User{}, nil }
`,
		"apps/api/users/sqlcdb/db.go": "package sqlcdb\n\ntype Queries struct{}\n",
		"apps/api/orders/module.go": `package orders

import (
	"github.com/fessalonline/garmi/pkg/modkit"

	"ex/api/users"
)

var Module = modkit.ModuleDef{
	Name:      "orders",
	Imports:   []modkit.Module{users.Module},
	Providers: []any{NewService},
	Exports:   []any{NewService},
}
`,
		"apps/api/orders/service.go": `package orders

import (
	"context"

	"ex/api/users"
)

type Service struct{ users *users.Service }

func NewService(u *users.Service) *Service { return &Service{users: u} }

func (s *Service) Owner(ctx context.Context) (users.User, error) { return s.users.Get(ctx, 1) }
`,
		"apps/api/pkg/platform/clock.go": "package platform\n\ntype Clock struct{}\n",
		"apps/api/cmd/api/main.go": `package main

import (
	"ex/api/orders"
	"ex/api/users"
)

func main() {
	u := users.NewService(users.NewRepository())
	_ = orders.NewService(u)
}
`,
		"apps/api/orders/service_test.go": "package orders\n\nimport _ \"ex/api/users/sqlcdb\"\n",
	}
}

func lint(t *testing.T, files map[string]string) *Report {
	t.Helper()
	ws, err := workspace.Load(writeTree(t, files))
	require.NoError(t, err)
	rep, err := Lint(ws)
	require.NoError(t, err)
	return rep
}

func TestCleanWorkspace(t *testing.T) {
	rep := lint(t, base())
	require.NoError(t, rep.Err())
	assert.Equal(t, []string{"ex/api/orders", "ex/api/users"}, rep.Features)
	assert.Equal(t, 5, rep.Packages)
}

func TestViolations(t *testing.T) {
	tests := map[string]struct {
		edit  func(map[string]string)
		rule  string
		wants []string
	}{
		"non-exported symbol": {
			edit: func(f map[string]string) {
				f["apps/api/orders/extra.go"] = "package orders\n\nimport \"ex/api/users\"\n\nvar _ = users.NewRepository\n"
			},
			rule: RuleExports,
			wants: []string{
				"apps/api/orders/extra.go:5:9: [exports] users.NewRepository is not exported by module \"users\"",
				"hint: add NewRepository to the Exports of users.Module, or use an exported symbol: Module, NewService, Repository, Service, User",
			},
		},
		"implementation import": {
			edit: func(f map[string]string) {
				f["apps/api/orders/extra.go"] = "package orders\n\nimport \"ex/api/users/sqlcdb\"\n\nvar _ sqlcdb.Queries\n"
			},
			rule:  RuleImpl,
			wants: []string{"apps/api/orders/extra.go:3:8: [impl] ex/api/orders imports ex/api/users/sqlcdb, an implementation package of feature \"users\""},
		},
		"missing module import": {
			edit: func(f map[string]string) {
				f["apps/api/orders/module.go"] = strings.Replace(f["apps/api/orders/module.go"], "Imports:   []modkit.Module{users.Module},", "", 1)
			},
			rule:  RuleImports,
			wants: []string{`[imports] feature "orders" uses module "users" but its ModuleDef does not import it`, "add users.Module to Imports"},
		},
		"platform imports feature": {
			edit: func(f map[string]string) {
				f["apps/api/pkg/platform/bad.go"] = "package platform\n\nimport \"ex/api/users\"\n\nvar _ = users.Module\n"
			},
			rule:  RulePlatform,
			wants: []string{"[platform] platform package ex/api/pkg/platform imports feature package ex/api/users"},
		},
		"export not provided type still checked": {
			edit: func(f map[string]string) {
				f["apps/api/cmd/tool/main.go"] = "package main\n\nimport \"ex/api/users/sqlcdb\"\n\nfunc main() { _ = sqlcdb.Queries{} }\n"
			},
			rule:  RuleImpl,
			wants: []string{"apps/api/cmd/tool/main.go:3:8: [impl]"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			files := base()
			tt.edit(files)
			rep := lint(t, files)
			require.Len(t, rep.Violations, 1, "%v", rep.Violations)
			assert.Equal(t, tt.rule, rep.Violations[0].Rule)
			for _, w := range tt.wants {
				assert.Contains(t, rep.Err().Error(), w)
			}
		})
	}
}

func TestFunctionStyleModuleAndAlias(t *testing.T) {
	files := base()
	files["apps/api/users/module.go"] = `package users

import mk "github.com/fessalonline/garmi/pkg/modkit"

func Def() mk.ModuleDef {
	return mk.ModuleDef{Name: "users", Providers: []any{NewRepository, NewService}, Exports: []any{NewService}}
}
`
	files["apps/api/orders/module.go"] = strings.Replace(files["apps/api/orders/module.go"], "users.Module", "users.Def()", 1)
	rep := lint(t, files)
	require.NoError(t, rep.Err())
}

// inferred turns base() into a workspace whose users module is inferred:
// no module.go, NewService exposed, and the generated files written as
// `garmi g wire` would.
func inferred(t *testing.T, withGenerated bool) map[string]string {
	t.Helper()
	files := base()
	delete(files, "apps/api/users/module.go")
	files["apps/api/users/service.go"] = strings.Replace(files["apps/api/users/service.go"],
		"func NewService(", "//go:expose\nfunc NewService(", 1)
	if withGenerated {
		// Render the expected files by linting once without them.
		root := writeTree(t, files)
		ws, err := workspace.Load(root)
		require.NoError(t, err)
		rep, err := Lint(ws)
		require.NoError(t, err)
		require.Len(t, rep.Violations, 1, "%v", rep.Violations)
		require.Equal(t, "apps/api/users/module_gen.go is missing", rep.Violations[0].Message)
		files["apps/api/users/module_gen.go"] = renderedModule(t, files)
	}
	return files
}

// renderedModule is the module_gen.go modinfer renders for users.
func renderedModule(t *testing.T, files map[string]string) string {
	t.Helper()
	fset := token.NewFileSet()
	p := &modinfer.Package{ImportPath: "ex/api/users", Rel: "users", Name: "users", Files: map[string]*ast.File{}, Fset: fset}
	for name, src := range files {
		if path.Dir(name) == "apps/api/users" && strings.HasSuffix(name, ".go") {
			f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
			require.NoError(t, err)
			p.Files[path.Base(name)] = f
		}
	}
	mods, err := modinfer.Infer([]*modinfer.Package{p})
	require.NoError(t, err)
	src, err := modinfer.RenderModule(mods["ex/api/users"])
	require.NoError(t, err)
	return string(src)
}

func TestInferredModule(t *testing.T) {
	rep := lint(t, inferred(t, true))
	require.NoError(t, rep.Err())
	assert.Equal(t, []string{"ex/api/orders", "ex/api/users"}, rep.Features)
}

func TestInferredModuleViolations(t *testing.T) {
	tests := map[string]struct {
		edit  func(map[string]string)
		rule  string
		wants []string
	}{
		"use of a symbol that is not exposed": {
			edit: func(f map[string]string) {
				f["apps/api/orders/extra.go"] = "package orders\n\nimport \"ex/api/users\"\n\nvar _ = users.NewRepository\n"
			},
			rule:  RuleExports,
			wants: []string{"users.NewRepository is not exported", "mark NewRepository (or the type it returns) //go:expose in apps/api/users"},
		},
		"stale module_gen.go": {
			edit: func(f map[string]string) {
				f["apps/api/users/module_gen.go"] = strings.Replace(f["apps/api/users/module_gen.go"], "Exports:   []any{NewService},\n", "", 1)
			},
			rule:  RuleGenerated,
			wants: []string{"apps/api/users/module_gen.go:1:1: [generated] apps/api/users/module_gen.go is out of date", "run `garmi g wire -p api`"},
		},
		"missing module_gen.go": {
			edit:  func(f map[string]string) { delete(f, "apps/api/users/module_gen.go") },
			rule:  RuleGenerated,
			wants: []string{"apps/api/users/module_gen.go is missing"},
		},
		"generated file no longer needed": {
			edit: func(f map[string]string) {
				f["apps/api/orders/new_gen.go"] = "// Code generated by garmi g wire. DO NOT EDIT.\n\npackage orders\n"
			},
			rule:  RuleGenerated,
			wants: []string{"apps/api/orders/new_gen.go is no longer needed"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			files := inferred(t, true)
			tt.edit(files)
			rep := lint(t, files)
			require.Len(t, rep.Violations, 1, "%v", rep.Violations)
			assert.Equal(t, tt.rule, rep.Violations[0].Rule)
			for _, w := range tt.wants {
				assert.Contains(t, rep.Err().Error(), w)
			}
		})
	}
}

func TestInferenceErrorFailsLint(t *testing.T) {
	files := inferred(t, true)
	files["apps/api/users/id.go"] = "package users\n\nfunc NewID() string { return \"\" }\n"
	ws, err := workspace.Load(writeTree(t, files))
	require.NoError(t, err)
	_, err = Lint(ws)
	assert.ErrorContains(t, err, "NewID (id.go:3) returns string")
}

func TestStalePropsTypes(t *testing.T) {
	site := "package api\n\nvar Globals = map[string]any{\"title\": (*string)(nil)}\n"
	want := propsgen.Header + "// Types of the template variables of the pages and layouts (Globals in the app's root package), as encoding/json sends them.\n\nexport interface PageProps {\n  title: string;\n}\n"
	tests := []struct {
		name  string
		files map[string]string
		msg   string
	}{
		{"missing", map[string]string{"apps/api/pages/index.ts": "x"}, "apps/api/pages/props.gen.ts is missing"},
		{"out of date", map[string]string{"apps/api/pages/index.ts": "x", "apps/api/pages/props.gen.ts": "old"}, "apps/api/pages/props.gen.ts is out of date"},
		{"no longer needed", map[string]string{"apps/api/pages/props.gen.ts": want}, "apps/api/pages/props.gen.ts is no longer needed"},
		{"current", map[string]string{"apps/api/pages/index.ts": "x", "apps/api/pages/props.gen.ts": want}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			files := base()
			files["apps/api/site.go"] = site
			for k, v := range tc.files {
				files[k] = v
			}
			rep := lint(t, files)
			var msgs []string
			for _, v := range rep.Violations {
				if v.Rule == RuleGenerated {
					msgs = append(msgs, v.Message)
				}
			}
			if tc.msg == "" {
				assert.Empty(t, msgs)
				return
			}
			assert.Equal(t, []string{tc.msg}, msgs)
		})
	}
}
