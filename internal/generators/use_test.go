package generators

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

// useWorkspace builds an api app with an auth module that exports a Guard
// middleware, a platform package whose Limiter is an external, and an
// orders module whose controller the test fills in.
func useWorkspace(t *testing.T) (string, func() *Context, func(rel, src string)) {
	t.Helper()
	return useWorkspaceAt(t, "")
}

func useWorkspaceAt(t *testing.T, garmiPath string) (string, func() *Context, func(rel, src string)) {
	t.Helper()
	root, ctx := newWorkspaceAt(t, garmiPath)
	run(t, ctx, "app", Options{Name: "api"})
	write := func(rel, src string) {
		t.Helper()
		p := filepath.Join(root, "apps/api", rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(src), 0o644))
	}
	write("auth/module.go", `package auth

import "github.com/fessalonline/garmi/pkg/modkit"

var Module = modkit.ModuleDef{
	Name:      "auth",
	Providers: []any{NewGuard, NewAudit},
	Exports:   []any{NewGuard},
}
`)
	write("auth/guard.go", `package auth

import "net/http"

type Guard struct{}

func NewGuard() *Guard { return &Guard{} }

func (g *Guard) Wrap(next http.Handler) http.Handler { return next }

// Audit has no Wrap method.
type Audit struct{}

func NewAudit() *Audit { return &Audit{} }
`)
	write("platform/limiter.go", `package platform

import "net/http"

type Limiter struct{}

func (l *Limiter) Wrap(next http.Handler) http.Handler { return next }
`)
	mainGo := filepath.Join(root, "apps/api/cmd/api/main.go")
	src, err := os.ReadFile(mainGo)
	require.NoError(t, err)
	s := strings.Replace(string(src), "type Externals struct {\n", "type Externals struct {\n\tLimiter *platform.Limiter\n", 1)
	s = strings.Replace(s, "import (\n", "import (\n\t\"demo/apps/api/platform\"\n", 1)
	require.NoError(t, os.WriteFile(mainGo, []byte(s), 0o644))
	write("orders/module.go", `package orders

import (
	"github.com/fessalonline/garmi/pkg/modkit"

	"demo/apps/api/auth"
)

var Module = modkit.ModuleDef{
	Name:        "orders",
	Imports:     []modkit.Module{auth.Module},
	Providers:   []any{NewTiming},
	Controllers: []any{NewController},
}
`)
	write("orders/timing.go", `package orders

import "net/http"

type Timing struct{}

func NewTiming() Timing { return Timing{} }

func (Timing) Wrap(next http.Handler) http.Handler { return next }
`)
	return root, ctx, func(rel, src string) { write(rel, src) }
}

const ordersController = `package orders

import "net/http"

// Controller serves orders.
//
//go:use auth.Guard
type Controller struct{}

func NewController() *Controller { return &Controller{} }

//go:route GET /orders
func (c *Controller) List(w http.ResponseWriter, r *http.Request) {}

//go:use Timing platform.Limiter auth.Guard
//go:route POST /orders
func (c *Controller) Create(w http.ResponseWriter, r *http.Request) {}
`

func TestWireUse(t *testing.T) {
	root, ctx, write := useWorkspace(t)
	write("orders/controller.go", ordersController)

	p := run(t, ctx, "wire", Options{Project: "api"})
	files := map[string]string{}
	for _, op := range p.Ops {
		files[op.Path] = string(op.Content)
	}
	routes := files["apps/api/orders/routes_gen.go"]
	wire := files["apps/api/cmd/api/wire_gen.go"]

	tests := []struct {
		name string
		got  string
		want string
	}{
		{"typed parameters in order of first use", routes, "func RegisterControllerRoutes(r *routing.Router, c *Controller, authGuard *auth.Guard, timing Timing, platformLimiter *platform.Limiter) error {"},
		{"controller-level entry wraps every route", routes, `r.Group("", authGuard.Wrap).HandleFunc("GET", "/orders", c.List)`},
		{"controller entries first, then the method's", routes, `r.Group("", authGuard.Wrap, timing.Wrap, platformLimiter.Wrap, authGuard.Wrap).HandleFunc("POST", "/orders", c.Create)`},
		{"imports the middleware packages", routes, "\t\"demo/apps/api/auth\"\n\t\"demo/apps/api/platform\"\n"},
		{"providers and externals as arguments", wire, "orders.RegisterControllerRoutes(r, c.OrdersController, c.AuthGuard, c.OrdersTiming, c.ext.Limiter)"},
		{"Container keeps the externals", wire, "\text Externals\n"},
		{"Build stores them", wire, "c.ext = ext\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Contains(t, tc.got, tc.want)
		})
	}

	// Regenerating is idempotent.
	gen, _ := Lookup("wire")
	again, err := gen.Run(ctx(), Options{Project: "api"})
	require.NoError(t, err)
	res, err := Apply(root, again, false, false)
	require.NoError(t, err)
	assert.Empty(t, res.Updated)
}

func TestWireUseWithoutExternalsKeepsContainer(t *testing.T) {
	_, ctx, write := useWorkspace(t)
	write("orders/controller.go", strings.Replace(ordersController, "Timing platform.Limiter auth.Guard", "Timing", 1))
	p := run(t, ctx, "wire", Options{Project: "api"})
	for _, op := range p.Ops {
		if op.Path == "apps/api/cmd/api/wire_gen.go" {
			assert.NotContains(t, string(op.Content), "\text Externals\n")
			assert.Contains(t, string(op.Content), "orders.RegisterControllerRoutes(r, c.OrdersController, c.AuthGuard, c.OrdersTiming)")
		}
	}
}

func TestWireUseErrors(t *testing.T) {
	tests := []struct {
		name string
		use  string
		want string
	}{
		{"unknown own type", "Missing", `apps/api/orders/controller.go:15:1: //go:use Missing: no provider of *demo/apps/api/orders.Missing or demo/apps/api/orders.Missing is visible in module "orders"`},
		{"unknown package", "billing.Guard", `//go:use billing.Guard: no type billing.Guard is visible in module "orders"`},
		{"not exported by its module", "auth.Audit", `//go:use auth.Audit: no type auth.Audit is visible`},
		{"no Wrap method", "Controller2", "Controller2 has no Wrap(http.Handler) http.Handler method"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, ctx, write := useWorkspace(t)
			write("orders/controller.go", strings.Replace(ordersController, "Timing platform.Limiter auth.Guard", tc.use, 1))
			write("orders/other.go", "package orders\n\ntype Controller2 struct{}\n\nfunc NewController2() *Controller2 { return nil }\n")
			if tc.use == "Controller2" {
				mod := filepath.Join(ctx().Root, "apps/api/orders/module.go")
				src, err := os.ReadFile(mod)
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(mod, []byte(strings.Replace(string(src), "NewTiming}", "NewTiming, NewController2}", 1)), 0o644))
			}
			gen, _ := Lookup("wire")
			_, err := gen.Run(ctx(), Options{Project: "api"})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "cannot resolve //go:use middleware")
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// TestWireUseCompiles builds and tests the wired app with the go command.
func TestWireUseCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code with the go command")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}
	repo, err := filepath.Abs("../..")
	require.NoError(t, err)
	root, ctx, write := useWorkspaceAt(t, repo)
	write("orders/controller.go", ordersController)
	write("orders/controller_test.go", `package orders

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fessalonline/garmi/pkg/routing"

	"demo/apps/api/auth"
	"demo/apps/api/platform"
)

func TestRoutesAreWrapped(t *testing.T) {
	r := routing.New()
	if err := RegisterControllerRoutes(r, NewController(), auth.NewGuard(), NewTiming(), &platform.Limiter{}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/orders", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("POST /orders = %d", w.Code)
	}
}
`)
	run(t, ctx, "wire", Options{Project: "api"})
	for _, args := range [][]string{{"vet", "./..."}, {"test", "./orders/..."}} {
		cmd := exec.Command(goBin, args...)
		cmd.Dir = filepath.Join(root, "apps/api")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "go %v: %s", args, out)
	}
}
