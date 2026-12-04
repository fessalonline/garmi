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

func TestMiddlewarePlans(t *testing.T) {
	root, ctx := newWorkspace(t)
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "app", Options{Name: "web", Kind: "web"})
	run(t, ctx, "app", Options{Name: "shared", Kind: "lib"})
	for _, app := range []string{"api", "web", "shared"} {
		run(t, ctx, "module", Options{Name: "auth", Project: app, Explicit: true})
	}
	dir := map[string]string{"api": "apps/api/auth", "web": "apps/web/auth", "shared": "libs/shared/auth"}

	tests := []struct {
		name      string
		opts      Options
		wantFile  string
		wantIn    []string
		notIn     []string
		providers string
		wantAfter []string
	}{
		{
			name: "basic in an api app", opts: Options{Name: "timing", Project: "api", Module: "auth"},
			wantFile: "timing.go", wantIn: []string{"func NewTiming(log *slog.Logger) *Timing", "func (m *Timing) Wrap(next http.Handler) http.Handler", "router.Use(container.AuthTiming.Wrap)"},
			providers: "NewService, NewTiming", wantAfter: []string{"garmi g wire -p api"},
		},
		{
			name: "guard in an api app answers JSON", opts: Options{Name: "guard", Project: "api", Module: "auth", Template: "guard"},
			wantFile: "guard.go", wantIn: []string{"type GuardPolicy interface", "ErrUnauthenticated = errors.New", "g.refuse(w, http.StatusUnauthorized)", `"application/json"`},
			notIn: []string{"LoginPath"}, providers: "NewService, NewTiming, NewDenyGuardPolicy, NewGuard",
		},
		{
			name: "second guard reuses the module's errors", opts: Options{Name: "admin", Project: "api", Module: "auth", Template: "guard"},
			wantFile: "admin.go", wantIn: []string{"type AdminPolicy interface", "errors.Is(err, ErrForbidden)"},
			notIn: []string{"ErrUnauthenticated = errors.New", "ErrForbidden = errors.New"},
		},
		{
			name: "guard in a web app redirects", opts: Options{Name: "guard", Project: "web", Module: "auth", Template: "guard"},
			wantFile: "guard.go", wantIn: []string{`const GuardLoginPath = "/login"`, "http.StatusSeeOther", "http.StatusForbidden"},
			notIn: []string{"application/json"},
		},
		{
			name: "recover in a web app renders a page", opts: Options{Name: "recover", Project: "web", Module: "auth", Template: "recover"},
			wantFile: "recover.go", wantIn: []string{"debug.Stack()", "text/html", "http.ErrAbortHandler"},
		},
		{
			name: "recover in a library", opts: Options{Name: "recover", Project: "shared", Module: "auth", Template: "recover"},
			wantFile: "recover.go", wantIn: []string{"http.Error(w, http.StatusText(http.StatusInternalServerError)"},
			wantAfter: []string{"garmi g wire -p shared"}, // a library's wire writes only inferred modules
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := run(t, ctx, "middleware", tc.opts)
			d := dir[tc.opts.Project]
			assert.Contains(t, paths(p), d+"/"+tc.wantFile)
			assert.Contains(t, paths(p), d+"/"+strings.TrimSuffix(tc.wantFile, ".go")+"_test.go")
			var content string
			for _, op := range p.Ops {
				if op.Path == d+"/"+tc.wantFile {
					content = string(op.Content)
				}
			}
			all := content + "\n" + strings.Join(p.Notes, "\n")
			for _, w := range tc.wantIn {
				assert.Contains(t, all, w)
			}
			for _, w := range tc.notIn {
				assert.NotContains(t, content, w)
			}
			if tc.providers != "" {
				mod, err := os.ReadFile(filepath.Join(root, d, "module.go"))
				require.NoError(t, err)
				assert.Contains(t, string(mod), "Providers:   []any{"+tc.providers+"}")
			}
			var after []string
			for _, a := range p.After {
				after = append(after, a.Describe)
			}
			if tc.wantAfter != nil || tc.opts.Project == "shared" {
				assert.Equal(t, tc.wantAfter, after)
			}
		})
	}
}

func TestMiddlewareRefusals(t *testing.T) {
	_, ctx := newWorkspace(t)
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "module", Options{Name: "auth", Project: "api"})
	run(t, ctx, "mobile-app", Options{Name: "phone"})
	tests := []struct {
		name string
		opts Options
		want string
	}{
		{"unknown template", Options{Name: "x", Project: "api", Module: "auth", Template: "interceptor"}, "--template must be basic, guard or recover"},
		{"missing module", Options{Name: "x", Project: "api", Module: "billing"}, `module "billing" not found`},
		{"no module flag", Options{Name: "x", Project: "api"}, "--module is required"},
		{"mobile app", Options{Name: "x", Project: "phone", Module: "auth"}, "phone is a mobile app"},
		{"bad name", Options{Name: "9x", Project: "api", Module: "auth"}, "invalid name"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gen, _ := Lookup("middleware")
			_, err := gen.Run(ctx(), tc.opts)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

// TestMiddlewareCompiles builds and tests every template in every flavour,
// attached with //go:use, using the go command.
func TestMiddlewareCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code with the go command")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}
	repo, err := filepath.Abs("../..")
	require.NoError(t, err)
	root, ctx := newWorkspaceAt(t, repo)
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "app", Options{Name: "web", Kind: "web"})
	run(t, ctx, "app", Options{Name: "shared", Kind: "lib"})
	for _, app := range []string{"api", "web", "shared"} {
		run(t, ctx, "module", Options{Name: "auth", Project: app})
		for _, tmpl := range []string{"basic", "guard", "recover"} {
			plan := run(t, ctx, "middleware", Options{Name: tmpl + "-mw", Project: app, Module: "auth", Template: tmpl})
			_, _, err := ApplyAll(root, &Plan{After: plan.After}, false, false, ctx().Now)
			require.NoError(t, err)
		}
	}
	// Attach the api guard to a controller in the same module.
	ctl := filepath.Join(root, "apps/api/auth/hello_controller.go")
	run(t, ctx, "controller", Options{Name: "hello", Project: "api", Module: "auth"})
	src, err := os.ReadFile(ctl)
	require.NoError(t, err)
	s := strings.Replace(string(src), "type HelloController struct", "//go:use GuardMw RecoverMw\ntype HelloController struct", 1)
	require.NoError(t, os.WriteFile(ctl, []byte(s), 0o644))
	p := run(t, ctx, "wire", Options{Project: "api"})
	for _, op := range p.Ops {
		if op.Path == "apps/api/auth/routes_gen.go" {
			assert.Contains(t, string(op.Content), `r.Group("", guardMw.Wrap, recoverMw.Wrap)`)
		}
	}

	for _, dir := range []string{"apps/api", "apps/web", "libs/shared"} {
		for _, args := range [][]string{{"vet", "./..."}, {"test", "./..."}} {
			cmd := exec.Command(goBin, args...)
			cmd.Dir = filepath.Join(root, dir)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s: go %v: %s", dir, args, out)
		}
	}
}
