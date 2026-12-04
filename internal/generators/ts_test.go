package generators

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"

	"github.com/fessalonline/garmi/pkg/tsmap"
)

// runAll runs a generator and applies its plan with the after steps.
func runAll(t *testing.T, root string, ctx func() *Context, name string, o Options) (*Result, []string) {
	t.Helper()
	gen, ok := Lookup(name)
	require.True(t, ok)
	plan, err := gen.Run(ctx(), o)
	require.NoError(t, err)
	res, notes, err := ApplyAll(root, plan, false, false, ctx().Now)
	require.NoError(t, err)
	return res, notes
}

func TestTSGenerators(t *testing.T) {
	root, ctx := newWorkspace(t)
	res, notes := runAll(t, root, ctx, "app", Options{Name: "web", Kind: "web", TS: true})
	for _, f := range []string{"apps/web/layouts/main.ts", "apps/web/pages/index.ts", "apps/web/pages/props.gen.ts"} {
		assert.Contains(t, res.Created, f)
	}
	assert.NoFileExists(t, filepath.Join(root, "apps/web/pages/index.gox"))
	yaml, err := os.ReadFile(filepath.Join(root, "apps/web/project.yaml"))
	require.NoError(t, err)
	assert.Contains(t, string(yaml), "dependsOn: [ssr]")
	siteTest, err := os.ReadFile(filepath.Join(root, "apps/web/site_test.go"))
	require.NoError(t, err)
	assert.Contains(t, string(siteTest), `CompiledTS: os.DirFS("dist/ssr/ts")`)
	assert.Contains(t, strings.Join(notes, "\n"), "garmi run ssr web")

	res, _ = runAll(t, root, ctx, "page", Options{Name: "users/[id]", Project: "web", TS: true})
	assert.Contains(t, res.Created, "apps/web/pages/users/[id].ts")
	page, err := os.ReadFile(filepath.Join(root, "apps/web/pages/users/[id].ts"))
	require.NoError(t, err)
	assert.Contains(t, string(page), `from "../props.gen"`)

	res, notes = runAll(t, root, ctx, "resource", Options{Name: "products", Project: "web", TS: true})
	for _, f := range []string{"apps/web/views/products/index.ts", "apps/web/views/products/show.ts", "apps/web/views/products/form.ts", "apps/web/views/products/props.gen.ts"} {
		assert.Contains(t, res.Created, f)
	}
	props, err := os.ReadFile(filepath.Join(root, "apps/web/views/products/props.gen.ts"))
	require.NoError(t, err)
	for _, want := range []string{"export interface Product {\n  id: number;\n  name: string;\n}", "products: Product[] | null;", "export type FormProps = Props;"} {
		assert.Contains(t, string(props), want)
	}
	assert.NotContains(t, strings.Join(notes, "\n"), "dependsOn", "the app's tests already compile TypeScript")
	ctl, err := os.ReadFile(filepath.Join(root, "apps/web/products/products_controller_test.go"))
	require.NoError(t, err)
	assert.Contains(t, string(ctl), `CompiledTS: os.DirFS("../dist/ssr/ts")`)

	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "app", Options{Name: "plain", Kind: "web"})
	run(t, ctx, "page", Options{Name: "about", Project: "plain"})
	tests := []struct {
		gen  string
		opts Options
		want string
	}{
		{"app", Options{Name: "svc", TS: true}, "--ts writes .ts pages and layouts, which belong to web apps"},
		{"resource", Options{Name: "items", Project: "api", TS: true}, "api is an api app: add --web <web-app>"},
		{"page", Options{Name: "about", Project: "plain", TS: true}, "pages/about.gox already serves this route"},
	}
	for _, tc := range tests {
		gen, _ := Lookup(tc.gen)
		_, err := gen.Run(ctx(), tc.opts)
		assert.ErrorContains(t, err, tc.want, tc.gen)
	}
	gen, _ := Lookup("resource")
	p, err := gen.Run(ctx(), Options{Name: "orders", Project: "api", Web: "plain", TS: true})
	require.NoError(t, err)
	assert.Contains(t, paths(p), "apps/plain/views/orders/show.ts")
	assert.Contains(t, strings.Join(p.Notes, "\n"), "add `dependsOn: [ssr]`", "plain's tests do not compile TypeScript yet")
}

// TestTSGeneratedCompiles type-checks what --ts generates with the native
// compiler named by GARMI_TSC.
func TestTSGeneratedCompiles(t *testing.T) {
	tsc := os.Getenv("GARMI_TSC")
	if tsc == "" {
		t.Skip("GARMI_TSC is not set")
	}
	root, ctx := newWorkspace(t)
	runAll(t, root, ctx, "app", Options{Name: "web", Kind: "web", TS: true})
	runAll(t, root, ctx, "page", Options{Name: "users/[id]", Project: "web", TS: true})
	runAll(t, root, ctx, "resource", Options{Name: "products", Project: "web", TS: true})
	dir := filepath.Join(root, "apps/web")
	proj := &tsmap.Project{Dir: dir}
	for _, f := range []string{"layouts/main.ts", "pages/index.ts", "pages/users/[id].ts", "views/products/index.ts", "views/products/show.ts", "views/products/form.ts"} {
		proj.Files = append(proj.Files, filepath.Join(dir, filepath.FromSlash(f)))
	}
	diags, err := proj.Compile(context.Background(), []string{tsc}, false)
	require.NoError(t, err)
	assert.Empty(t, diags)
}
