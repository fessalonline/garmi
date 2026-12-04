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
)

func TestParseConfigKey(t *testing.T) {
	tests := []struct {
		spec    string
		want    configKey
		wantErr string
	}{
		{spec: "BASE_URL:url=https://api.example.com", want: configKey{Name: "BASE_URL", Env: "PAY_BASE_URL", Type: "url", Field: "BaseURL", GoType: "*url.URL", Getter: "URL", Default: `"https://api.example.com"`, Raw: "https://api.example.com", Example: "https://example.com"}},
		{spec: "API_KEY:secret", want: configKey{Name: "API_KEY", Env: "PAY_API_KEY", Type: "secret", Field: "APIKey", GoType: "config.Secret", Getter: "Secret", Default: `""`, Required: true, Example: "example-secret"}},
		{spec: "REGION", want: configKey{Name: "REGION", Env: "PAY_REGION", Type: "string", Field: "Region", GoType: "string", Getter: "String", Default: `""`, Required: true, Example: "example"}},
		{spec: "RETRIES:int=3", want: configKey{Name: "RETRIES", Env: "PAY_RETRIES", Type: "int", Field: "Retries", GoType: "int", Getter: "Int", Default: "3", Raw: "3", Example: "42"}},
		{spec: "TIMEOUT:duration=1m30s", want: configKey{Name: "TIMEOUT", Env: "PAY_TIMEOUT", Type: "duration", Field: "Timeout", GoType: "time.Duration", Getter: "Duration", Default: "90 * time.Second", Raw: "1m30s", Example: "5s"}},
		{spec: "DEBUG:bool=", wantErr: `default "" is not a valid boolean`},
		{spec: "base_url:url", wantErr: "upper-case letters"},
		{spec: "X:float", wantErr: `unknown type "float"`},
		{spec: "X:int=many", wantErr: `default "many" is not a valid integer`},
		{spec: "X:url=localhost", wantErr: "not a valid absolute URL"},
		{spec: "X:secret=hunter2", wantErr: "a secret has no default"},
	}
	for _, tc := range tests {
		t.Run(tc.spec, func(t *testing.T) {
			got, err := parseConfigKey(tc.spec, "PAY")
			if tc.wantErr != "" {
				assert.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
	assert.Equal(t, "time.Hour", durationLiteral(time.Hour))
	assert.Equal(t, "250 * time.Millisecond", durationLiteral(250*time.Millisecond))
	assert.Equal(t, "0", durationLiteral(0))
}

func TestConfigGenerator(t *testing.T) {
	root, ctx := newWorkspace(t)
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "module", Options{Name: "payments", Project: "api", Explicit: true})
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(root, rel))
		require.NoError(t, err)
		return string(b)
	}

	p := run(t, ctx, "config", Options{Name: "payments", Project: "api", Keys: []string{"API_KEY:secret", "RETRIES:int=3"}})
	assert.Equal(t, []string{"apps/api/payments/config.go", "apps/api/payments/config_test.go", "apps/api/payments/module.go", "apps/api/.env.example"}, paths(p))
	cfg := read("apps/api/payments/config.go")
	for _, want := range []string{
		"\t// APIKey is read from PAYMENTS_API_KEY (required).\n\tAPIKey config.Secret\n",
		`r := config.NewReader(src, "PAYMENTS").Require("API_KEY")`,
		`Retries: r.Int("RETRIES", 3),`,
	} {
		assert.Contains(t, cfg, want)
	}
	assert.Contains(t, read("apps/api/payments/module.go"), "Providers:   []any{NewService, NewConfig}")
	assert.Contains(t, read("apps/api/payments/config_test.go"), `{"PAYMENTS_RETRIES invalid", withConfigValue("PAYMENTS_RETRIES", "not valid"), config.ErrInvalid}`)
	assert.Contains(t, read("apps/api/.env.example"), "\n# payments module\nPAYMENTS_API_KEY= # required\nPAYMENTS_RETRIES=3\n")
	assert.Equal(t, []string{"garmi g wire -p api"}, func() (out []string) {
		for _, a := range p.After {
			out = append(out, a.Describe)
		}
		return
	}())

	// A second run extends config.go, its test and .env.example.
	p = run(t, ctx, "config", Options{Name: "payments", Project: "api", Keys: []string{"BASE_URL:url=https://pay.example.com", "WAIT:duration=10s", "REGION"}})
	cfg = read("apps/api/payments/config.go")
	for _, want := range []string{
		"\t\"net/url\"\n\t\"time\"\n",
		`.Require("API_KEY", "REGION")`,
		"\tBaseURL *url.URL\n",
		`BaseURL: r.URL("BASE_URL", "https://pay.example.com"),`,
		`Wait:    r.Duration("WAIT", 10*time.Second),`,
		`Region:  r.String("REGION", ""),`,
	} {
		assert.Contains(t, cfg, want)
	}
	assert.Contains(t, read("apps/api/payments/config_test.go"), `"PAYMENTS_REGION":   "example",`)
	env := read("apps/api/.env.example")
	assert.Equal(t, 1, strings.Count(env, "PAYMENTS_API_KEY="), "existing keys are not repeated")
	assert.Contains(t, env, "PAYMENTS_REGION= # required\n")

	gen, _ := Lookup("config")
	_, err := gen.Run(ctx(), Options{Name: "payments", Project: "api", Keys: []string{"REGION"}})
	assert.ErrorContains(t, err, "Config already has a field Region")
}

func TestConfigRefusals(t *testing.T) {
	root, ctx := newWorkspace(t)
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "app", Options{Name: "old"})
	run(t, ctx, "app", Options{Name: "web", Kind: "web"})
	run(t, ctx, "app", Options{Name: "shared", Kind: "lib"})
	run(t, ctx, "mobile-app", Options{Name: "phone"})
	for _, app := range []string{"api", "old", "shared"} {
		run(t, ctx, "module", Options{Name: "payments", Project: app, Explicit: true})
	}
	run(t, ctx, "module", Options{Name: "custom", Project: "api", Explicit: true})
	require.NoError(t, os.WriteFile(filepath.Join(root, "apps/api/custom/config.go"), []byte("package custom\n\ntype Config struct{}\n"), 0o644))
	// Apps from before ADR 0006 have no Env external.
	for _, app := range []string{"old", "web"} {
		mainGo := filepath.Join(root, "apps", app, "cmd", app, "main.go")
		src, err := os.ReadFile(mainGo)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(mainGo, []byte(strings.Replace(string(src), "\tEnv config.Source\n", "", 1)), 0o644))
	}

	tests := []struct {
		gen  string
		name string
		opts Options
		want string
	}{
		{"config", "no Env external", Options{Name: "payments", Project: "old"}, "apps/old/cmd/old/main.go has no `Env config.Source` field in Externals"},
		{"config", "mobile app", Options{Name: "payments", Project: "phone"}, "phone is a mobile app"},
		{"config", "missing module", Options{Name: "billing", Project: "api"}, `module "billing" not found`},
		{"config", "same key twice", Options{Name: "payments", Project: "api", Keys: []string{"A", "A:int=1"}}, "--key A is given twice"},
		{"config", "hand-written config.go", Options{Name: "custom", Project: "api", Keys: []string{"A"}}, "add the keys by hand:\n  A string  // CUSTOM_A: r.String(\"A\", \"\")"},
		{"resource", "--web without Env", Options{Name: "orders", Project: "api", Web: "web"}, "the web pages read the api app's URL through config"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gen, _ := Lookup(tc.gen)
			_, err := gen.Run(ctx(), tc.opts)
			assert.ErrorContains(t, err, tc.want)
		})
	}

	// A library module needs no Env: the apps that import it supply one.
	p := run(t, ctx, "config", Options{Name: "payments", Project: "shared", Keys: []string{"A"}})
	require.Len(t, p.After, 1)
	assert.Equal(t, "garmi g wire -p shared", p.After[0].Describe, "a library's wire writes only inferred modules")
}

func TestRemoveFromModuleListAndAddImport(t *testing.T) {
	src := []byte("package x\n\nimport \"github.com/fessalonline/garmi/pkg/modkit\"\n\nvar Module = modkit.ModuleDef{\n\tProviders: []any{NewA, NewB, NewC},\n}\n")
	tests := []struct {
		item string
		want string
	}{
		{"NewA", "[]any{NewB, NewC}"},
		{"NewB", "[]any{NewA, NewC}"},
		{"NewC", "[]any{NewA, NewB}"},
	}
	for _, tc := range tests {
		t.Run(tc.item, func(t *testing.T) {
			out, changed, err := RemoveFromModuleList(src, "Providers", tc.item)
			require.NoError(t, err)
			assert.True(t, changed)
			assert.Contains(t, string(out), tc.want)
		})
	}
	_, changed, err := RemoveFromModuleList(src, "Providers", "NewZ")
	require.NoError(t, err)
	assert.False(t, changed)

	out, err := addImport(src, "time")
	require.NoError(t, err)
	assert.Contains(t, string(out), "package x\n\nimport \"time\"\n\nimport \"github.com/fessalonline/garmi/pkg/modkit\"\n")
	out, err = addImport([]byte("package x\n\nimport (\n\t\"fmt\"\n)\n\nvar _ = fmt.Sprint\n"), "errors")
	require.NoError(t, err)
	assert.Contains(t, string(out), "import (\n\t\"errors\"\n\t\"fmt\"\n)")
	again, err := addImport(out, "errors")
	require.NoError(t, err)
	assert.Equal(t, out, again, "already imported")
}

// TestConfigCompiles builds and tests generated config, the app templates
// that supply Env, and a resource client that reads its URL through config.
func TestConfigCompiles(t *testing.T) {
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
	run(t, ctx, "module", Options{Name: "payments", Project: "api"})
	for _, keys := range [][]string{
		{"API_KEY:secret", "RETRIES:int=3"},
		{"BASE_URL:url=https://pay.example.com", "WAIT:duration=10s", "DEBUG:bool=false", "REGION"},
	} {
		run(t, ctx, "config", Options{Name: "payments", Project: "api", Keys: keys})
	}
	gen, _ := Lookup("resource")
	plan, err := gen.Run(ctx(), Options{Name: "orders", Project: "api", Web: "web"})
	require.NoError(t, err)
	_, _, err = ApplyAll(root, plan, false, false, ctx().Now)
	require.NoError(t, err)
	_, _, err = ApplyAll(root, &Plan{After: []AfterStep{{Describe: "wire", Run: func(c *Context) (*Plan, error) { return genWire(c, Options{Project: "api"}) }}}}, false, false, ctx().Now)
	require.NoError(t, err)
	wire, err := os.ReadFile(filepath.Join(root, "apps/api/cmd/api/wire_gen.go"))
	require.NoError(t, err)
	assert.Contains(t, string(wire), "paymentsConfig, err := payments.NewConfig(ext.Env)")

	for _, dir := range []string{"apps/api", "apps/web"} {
		for _, args := range [][]string{{"vet", "./..."}, {"test", "./..."}} {
			cmd := exec.Command(goBin, args...)
			cmd.Dir = filepath.Join(root, dir)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s: go %v: %s", dir, args, out)
		}
	}
}
