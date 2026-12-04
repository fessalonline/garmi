package generators

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

func TestResourceShapes(t *testing.T) {
	_, ctx := newWorkspace(t)
	run(t, ctx, "app", Options{Name: "web", Kind: "web"})
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "app", Options{Name: "shared", Kind: "lib"})

	tests := []struct {
		name      string
		opts      Options
		wantFiles []string
		notFiles  []string
		wantAfter []string
	}{
		{
			name: "web app: MVC, explicit module",
			opts: Options{Name: "products", Project: "web", Explicit: true},
			wantFiles: []string{
				"apps/web/products/module.go", "apps/web/products/service.go", "apps/web/products/repository_sqlc.go",
				"apps/web/products/products_controller.go", "apps/web/products/products_controller_test.go",
				"apps/web/products/views.go", "apps/web/views/products/index.gox", "apps/web/views/products/show.gox",
				"apps/web/views/products/form.gox", "apps/web/migrations/20260102030405_create_products.up.sql",
			},
			wantAfter: []string{"garmi g wire -p web"},
		},
		{
			name:      "api app: JSON",
			opts:      Options{Name: "invoices", Project: "api"},
			wantFiles: []string{"apps/api/invoices/invoices_controller.go", "apps/api/invoices/service.go", "apps/api/invoices/sqlcdb/queries.sql.go"},
			notFiles:  []string{"apps/api/invoices/views.go", "apps/api/invoices/module.go", "apps/web/invoices/module.go"},
			wantAfter: []string{"garmi g wire -p api"},
		},
		{
			name: "api app with --web: JSON plus pages calling it",
			opts: Options{Name: "orders", Project: "api", Web: "web"},
			wantFiles: []string{
				"apps/api/orders/orders_controller.go", "apps/web/orders/client.go", "apps/web/orders/client_test.go",
				"apps/web/orders/orders_controller.go", "apps/web/orders/views.go", "apps/web/views/orders/form.gox",
			},
			notFiles:  []string{"apps/web/orders/service.go", "apps/web/orders/repository_sqlc.go", "apps/web/migrations"},
			wantAfter: []string{"garmi g wire -p api", "garmi g wire -p web"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gen, _ := Lookup("resource")
			p, err := gen.Run(ctx(), tc.opts)
			require.NoError(t, err)
			got := strings.Join(paths(p), "\n")
			for _, f := range tc.wantFiles {
				assert.Contains(t, got, f)
			}
			for _, f := range tc.notFiles {
				assert.NotContains(t, got, f)
			}
			var after []string
			for _, a := range p.After {
				after = append(after, a.Describe)
			}
			assert.Equal(t, tc.wantAfter, after)
		})
	}

	// The web controller renders typed views; the api client reads API_URL through config.
	gen, _ := Lookup("resource")
	p, err := gen.Run(ctx(), Options{Name: "orders", Project: "api", Web: "web"})
	require.NoError(t, err)
	for _, op := range p.Ops {
		switch op.Path {
		case "apps/web/orders/client.go":
			assert.Contains(t, string(op.Content), `r.URL("API_URL", "http://localhost:8081")`)
		case "apps/web/orders/orders_controller.go":
			assert.Contains(t, string(op.Content), "store Store")
			assert.Contains(t, string(op.Content), `c.views.Render(w, r, "orders/show"`)
		case "apps/web/orders/views.go":
			assert.Contains(t, string(op.Content), `"order":  (*Order)(nil)`)
		}
	}
}

func TestResourceRefusals(t *testing.T) {
	root, ctx := newWorkspace(t)
	run(t, ctx, "app", Options{Name: "web", Kind: "web"})
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "app", Options{Name: "shared", Kind: "lib"})
	run(t, ctx, "app", Options{Name: "old", Kind: "web"})
	run(t, ctx, "app", Options{Name: "worker"})
	// A web app from before ADR 0005, and an app without a database.
	oldMain := filepath.Join(root, "apps/old/cmd/old/main.go")
	src, _ := os.ReadFile(oldMain)
	require.NoError(t, os.WriteFile(oldMain, []byte(strings.Replace(string(src), "\tViews  *mvc.Views\n", "", 1)), 0o644))
	workerMain := filepath.Join(root, "apps/worker/cmd/worker/main.go")
	src, _ = os.ReadFile(workerMain)
	require.NoError(t, os.WriteFile(workerMain, []byte(strings.Replace(string(src), "\tWork   uow.UnitOfWork\n", "", 1)), 0o644))
	run(t, ctx, "resource", Options{Name: "products", Project: "web"})

	tests := []struct {
		name string
		opts Options
		want string
	}{
		{"lib", Options{Name: "items", Project: "shared"}, "shared is a lib"},
		{"neither api nor web", Options{Name: "items", Project: "worker"}, "worker is neither"},
		{"--web with a web target", Options{Name: "items", Project: "web", Web: "web"}, "web is a web app"},
		{"--web naming an api app", Options{Name: "items", Project: "api", Web: "api"}, "not a web app"},
		{"existing module", Options{Name: "products", Project: "web"}, "apps/web/products already exists"},
		{"old web app", Options{Name: "items", Project: "old"}, "Views *mvc.Views"},
		{"reserved view variable", Options{Name: "forms", Project: "api"}, `"form" is reserved`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gen, _ := Lookup("resource")
			_, err := gen.Run(ctx(), tc.opts)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

func TestApplyAllRunsAfterSteps(t *testing.T) {
	root, ctx := newWorkspace(t)
	run(t, ctx, "app", Options{Name: "web", Kind: "web"})
	gen, _ := Lookup("resource")
	p, err := gen.Run(ctx(), Options{Name: "products", Project: "web"})
	require.NoError(t, err)

	_, notes, err := ApplyAll(root, p, true, false, ctx().Now)
	require.NoError(t, err)
	assert.Contains(t, notes, "would run garmi g wire -p web")
	assert.NoFileExists(t, filepath.Join(root, "apps/web/products/module.go"), "dry run writes nothing")

	res, _, err := ApplyAll(root, p, false, false, ctx().Now)
	require.NoError(t, err)
	assert.Contains(t, res.Created, "apps/web/products/routes_gen.go", "wire ran after the files were written")
	wire, err := os.ReadFile(filepath.Join(root, "apps/web/cmd/web/wire_gen.go"))
	require.NoError(t, err)
	assert.Contains(t, string(wire), "products.Views,")
	assert.Contains(t, string(wire), "products.NewProductsController(productsService, ext.Views)")
}
