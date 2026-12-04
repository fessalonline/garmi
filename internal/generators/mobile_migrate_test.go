package generators

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"

	"github.com/fessalonline/garmi/internal/workspace"
)

func readRel(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	require.NoError(t, err)
	return string(b)
}

func TestMobileGenerators(t *testing.T) {
	root, ctx := newWorkspace(t)
	run(t, ctx, "app", Options{Name: "web", Kind: "web"})

	p := run(t, ctx, "mobile-app", Options{Name: "phone"})
	ps := paths(p)
	assert.Contains(t, ps, "apps/phone/pages/index.gox")
	assert.Contains(t, ps, "apps/phone/android/app/src/main/java/com/example/phone/MainActivity.kt")
	assert.Contains(t, ps, "apps/phone/ios/project.yml")
	assert.Contains(t, readRel(t, root, "go.work"), "./apps/phone")
	assert.Contains(t, readRel(t, root, "apps/phone/project.yaml"), "executor: mobile-build")

	p = run(t, ctx, "mobile-app", Options{Name: "shop", Web: "web", AppID: "com.acme.shop"})
	ps = paths(p)
	assert.Contains(t, ps, "apps/web/layouts/mobile.gox", "the web app gets a mobile layout")
	assert.NotContains(t, ps, "apps/shop/pages/index.gox", "pages come from the web app")
	assert.Contains(t, readRel(t, root, "apps/shop/app.go"), `site "demo/apps/web"`)
	assert.Contains(t, readRel(t, root, "apps/shop/android/app/build.gradle.kts"), `"com.acme.shop"`)
	assert.Contains(t, readRel(t, root, "apps/shop/project.yaml"), "dependencies: [web]")

	gen, _ := Lookup("mobile-app")
	_, err := gen.Run(ctx(), Options{Name: "bad", AppID: "Not An ID"})
	assert.ErrorContains(t, err, "invalid --app-id")
	_, err = gen.Run(ctx(), Options{Name: "x", Web: "phone"})
	assert.ErrorContains(t, err, "not a web app")
	_, err = gen.Run(ctx(), Options{Name: "phone"})
	assert.ErrorContains(t, err, "already exists")

	p = run(t, ctx, "mobile-lib", Options{Name: "kit"})
	assert.Equal(t, []string{"libs/kit/go.mod", "go.work", "libs/kit/project.yaml", "libs/kit/kit.go", "libs/kit/kit_test.go", "libs/kit/README.md"}, paths(p))
	assert.Contains(t, readRel(t, root, "libs/kit/project.yaml"), "mode: bind")

	p = run(t, ctx, "mobile-native", Options{Name: "nat"})
	assert.Contains(t, paths(p), "apps/nat/ui/app.goxui")
	assert.Contains(t, strings.Join(p.Notes, "\n"), "EXPERIMENTAL")

	p = run(t, ctx, "interop-flutter", Options{Name: "bridge"})
	assert.Contains(t, paths(p), "libs/bridge/flutter/lib/bridge_bridge.dart")
	assert.Contains(t, readRel(t, root, "libs/bridge/ffi/main.go"), "//export GarmiCall")
	fgen, _ := Lookup("interop-flutter")
	_, err = fgen.Run(ctx(), Options{Name: "y", Bridge: "synurang"})
	assert.ErrorContains(t, err, "does not bundle synurang")
}

func TestTSScanner(t *testing.T) {
	src := `
@Controller('users')
export class UsersController {
  constructor(private readonly svc: UsersService, @Inject(TOKEN) cfg: Config) {}

  // comment with @Get('fake')
  @Get(':id')
  @HttpCode(200)
  async findOne(@Param('id') id: string, @Query() q?: Record<string, string>): Promise<User | null> {
    if (x) { return { a: "}" }; }
  }

  private readonly cache = new Map<string, User>();
}
export interface User { id: number; tags?: string[] }
`
	cs := scanClasses(src, "x.ts")
	require.Len(t, cs, 2)
	c := cs[0]
	assert.Equal(t, "UsersController", c.Name)
	d, ok := c.decorator("Controller")
	require.True(t, ok)
	assert.Equal(t, "users", unquote(d.Args))
	require.Len(t, c.Members, 3)
	ctor, m, f := c.Members[0], c.Members[1], c.Members[2]
	assert.Equal(t, []string{"svc", "cfg"}, []string{ctor.Params[0].Name, ctor.Params[1].Name})
	assert.Equal(t, "UsersService", ctor.Params[0].Type)
	assert.Equal(t, "findOne", m.Name)
	assert.True(t, m.has("async"))
	assert.Equal(t, "Promise<User | null>", m.Type)
	assert.Len(t, m.Decorators, 2)
	assert.Equal(t, "Param", m.Params[0].Decorators[0].Name)
	assert.True(t, m.Params[1].Optional)
	assert.Equal(t, 9, m.Line, "line of the signature")
	assert.False(t, f.Method)
	assert.Equal(t, "cache", f.Name)
	assert.True(t, cs[1].Interface)
	assert.Equal(t, "tags", cs[1].Members[1].Name)
	assert.True(t, cs[1].Members[1].Optional)

	known := map[string]bool{"User": true}
	for in, want := range map[string]string{"Promise<User | null>": "User", "string[]": "[]string", "'a' | 'b'": "string",
		"Array<number>": "[]float64", "Date": "time.Time", "Promise<void>": "", "Foo": "any"} {
		got, _ := goType(in, known)
		assert.Equal(t, want, got, in)
	}
	assert.Equal(t, "GetUsersByID", handlerName("GET", "/users/:id"))
	assert.Equal(t, "userID", goLocal("userId"))
	assert.Equal(t, "type_", goLocal("type"))
}

const fixtures = "testdata/migrate"

func TestMigratePlans(t *testing.T) {
	root, ctx := newWorkspace(t)
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "app", Options{Name: "web", Kind: "web"})
	abs := func(s string) string { a, _ := filepath.Abs(filepath.Join(fixtures, s)); return a }

	p := run(t, ctx, "migrate", Options{From: "nestjs", Source: abs("nestjs"), Project: "api"})
	assert.Equal(t, []string{"apps/api/health/types.go", "apps/api/health/health_controller.go", "apps/api/health/module.go",
		"apps/api/users/types.go", "apps/api/users/users_service.go", "apps/api/users/users_controller.go", "apps/api/users/module.go"}, paths(p))
	ctl := readRel(t, root, "apps/api/users/users_controller.go")
	assert.Contains(t, ctl, "//go:route DELETE /users/:id")
	assert.Contains(t, ctl, "c.usersService.FindOne(r.Context(), idNum)")
	assert.Contains(t, ctl, "writeJSON(w, http.StatusCreated, res)")
	assert.Contains(t, readRel(t, root, "apps/api/users/module.go"), "Exports:     []any{NewUsersService}")
	assert.NotContains(t, readRel(t, root, "apps/api/users/users_service.go"), "Audit", "private methods are not migrated")

	p = run(t, ctx, "migrate", Options{From: "express", Source: abs("express"), Project: "api", Module: "legacy"})
	users := readRel(t, root, "apps/api/legacy/users_controller.go")
	assert.Contains(t, users, "//go:route DELETE /api/users/:id/sessions/:sid", "mounted under app.use('/api')")
	assert.Contains(t, readRel(t, root, "apps/api/legacy/app_controller.go"), "//go:route GET /health")

	p = run(t, ctx, "migrate", Options{From: "nextjs", Source: abs("nextjs"), Project: "web"})
	assert.ElementsMatch(t, []string{"apps/web/pages/pricing.gox", "apps/web/pages/blog/[slug].gox", "apps/web/pages/about.gox",
		"apps/web/pages/users/[id].gox"}, paths(p))
	notes := strings.Join(p.Notes, "\n")
	assert.Contains(t, notes, "catch-all")
	assert.Contains(t, notes, "API route")

	gen, _ := Lookup("migrate")
	for _, tc := range []struct {
		o    Options
		want string
	}{
		{Options{From: "rails", Source: abs("nestjs"), Project: "api"}, "--from must be"},
		{Options{Source: abs("nestjs"), Project: "api"}, "--from is required"},
		{Options{From: "nestjs", Project: "api"}, "give the source directory"},
		{Options{From: "nestjs", Source: abs("nestjs"), Project: "api"}, "already exists"},
		{Options{From: "nestjs", Source: abs("express"), Project: "api"}, "no @Module"},
		{Options{From: "nextjs", Source: abs("nextjs"), Project: "api"}, "no pages/"},
	} {
		_, err := gen.Run(ctx(), tc.o)
		assert.ErrorContains(t, err, tc.want)
	}
}

// TestGeneratedCodeCompiles builds migrated and scaffolded code against
// this repository with the real Go toolchain.
func TestGeneratedCodeCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code with the go command")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}
	repo, err := filepath.Abs("../..")
	require.NoError(t, err)
	root := filepath.Join(t.TempDir(), "demo")
	gen, _ := Lookup("workspace")
	plan, err := gen.Run(&Context{Root: root}, Options{Name: "demo", GarmiPath: repo})
	require.NoError(t, err)
	_, err = Apply(root, plan, false, false)
	require.NoError(t, err)
	ctx := func() *Context {
		ws, err := workspace.Load(root)
		require.NoError(t, err)
		return &Context{Root: root, Workspace: ws, Now: time.Now}
	}
	abs := func(s string) string { a, _ := filepath.Abs(filepath.Join(fixtures, s)); return a }
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "app", Options{Name: "web", Kind: "web"})
	run(t, ctx, "migrate", Options{From: "nestjs", Source: abs("nestjs"), Project: "api"})
	run(t, ctx, "migrate", Options{From: "express", Source: abs("express"), Project: "api", Module: "legacy"})
	run(t, ctx, "wire", Options{Project: "api"})
	run(t, ctx, "mobile-app", Options{Name: "phone"})
	run(t, ctx, "mobile-app", Options{Name: "shop", Web: "web"})
	run(t, ctx, "mobile-lib", Options{Name: "kit"})

	for _, dir := range []string{"apps/api", "apps/phone", "apps/shop", "libs/kit"} {
		for _, env := range [][]string{nil, {"GOOS=android", "GOARCH=arm64"}} {
			cmd := exec.Command(goBin, "vet", "./...")
			cmd.Dir = filepath.Join(root, dir)
			cmd.Env = append(os.Environ(), env...)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s %v: %s", dir, env, out)
		}
	}
	cmd := exec.Command(goBin, "test", "./...")
	cmd.Dir = filepath.Join(root, "apps/phone")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
}
