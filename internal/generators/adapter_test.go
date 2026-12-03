package generators

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mailerPort exercises imported types, named and unnamed parameters,
// several results, a method without an error result, and a variadic
// parameter.
const mailerPort = `package notify

import (
	"context"
	tm "time"
)

// Message is an email.
type Message struct{ To, Body string }

// Mailer sends email.
type Mailer interface {
	Send(ctx context.Context, m Message) error
	Queue(context.Context, ...Message) (id string, at tm.Time, err error)
	Name() string
	Close()
}
`

func adapterWorkspace(t *testing.T, garmiPath string) (string, func() *Context) {
	t.Helper()
	root, ctx := newWorkspaceAt(t, garmiPath)
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "module", Options{Name: "notify", Project: "api"})
	require.NoError(t, os.WriteFile(filepath.Join(root, "apps/api/notify/mailer.go"), []byte(mailerPort), 0o644))
	return root, ctx
}

func TestAdapterStubs(t *testing.T) {
	root, ctx := adapterWorkspace(t, "")
	p := run(t, ctx, "adapter", Options{Name: "smtp", Project: "api", Module: "notify", Port: "Mailer"})
	assert.Equal(t, []string{"apps/api/notify/smtp.go", "apps/api/notify/smtp_test.go", "apps/api/notify/module.go"}, paths(p))
	src := string(p.Ops[0].Content)
	test := string(p.Ops[1].Content)
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"constructor returns the port", src, "func NewSmtp() Mailer {"},
		{"compile-time assertion", src, "var _ Mailer = (*Smtp)(nil)"},
		{"error method", src, "func (a *Smtp) Send(ctx context.Context, m Message) error {\n\treturn fmt.Errorf(\"smtp.Send: %w\", errors.ErrUnsupported)\n}"},
		{"several results, aliased import, variadic", src, "func (a *Smtp) Queue(_ context.Context, _ ...Message) (string, tm.Time, error) {\n\treturn *new(string), *new(tm.Time), fmt.Errorf(\"smtp.Queue: %w\", errors.ErrUnsupported)\n}"},
		{"no error result panics", src, "func (a *Smtp) Name() string {\n\tpanic(fmt.Errorf(\"smtp.Name: %w\", errors.ErrUnsupported))\n}"},
		{"aliased import kept", src, "tm \"time\""},
		{"test calls with zero values", test, `{"Send", func() error { err := adapter.Send(*new(context.Context), *new(Message)); return err }},`},
		{"test skips the variadic argument", test, `_, _, err := adapter.Queue(*new(context.Context)); return err`},
		{"test recovers panics", test, "defer func() { err, _ = recover().(error) }()"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Contains(t, tc.got, tc.want)
		})
	}
	mod, err := os.ReadFile(filepath.Join(root, "apps/api/notify/module.go"))
	require.NoError(t, err)
	assert.Contains(t, string(mod), "Providers:   []any{NewService, NewSmtp}")
	assert.Equal(t, "garmi g wire -p api", p.After[0].Describe)

	// One provider per port: a second adapter is refused, or replaces the first.
	gen, _ := Lookup("adapter")
	_, err = gen.Run(ctx(), Options{Name: "ses", Project: "api", Module: "notify", Port: "Mailer"})
	assert.ErrorContains(t, err, "NewSmtp already provides Mailer in apps/api/notify/module.go; pass --replace")
	run(t, ctx, "adapter", Options{Name: "ses", Project: "api", Module: "notify", Port: "Mailer", Replace: true})
	mod, err = os.ReadFile(filepath.Join(root, "apps/api/notify/module.go"))
	require.NoError(t, err)
	assert.Contains(t, string(mod), "Providers:   []any{NewService, NewSes}")
	assert.FileExists(t, filepath.Join(root, "apps/api/notify/smtp.go"), "the replaced adapter's file stays")
}

func TestAdapterCreatesPortAndHTTP(t *testing.T) {
	root, ctx := newWorkspace(t)
	run(t, ctx, "app", Options{Name: "api"})
	run(t, ctx, "module", Options{Name: "payments", Project: "api"})
	p := run(t, ctx, "adapter", Options{Name: "stripe", Project: "api", Module: "payments", Port: "Charger", HTTP: true})
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(root, rel))
		require.NoError(t, err)
		return string(b)
	}
	assert.Contains(t, read("apps/api/payments/domain.go"), "type Charger interface {\n\tDo(ctx context.Context) error\n}")
	cfg := read("apps/api/payments/config.go")
	assert.Contains(t, cfg, `StripeBaseURL: r.URL("STRIPE_BASE_URL", ""),`)
	assert.Contains(t, cfg, `StripeTimeout: r.Duration("STRIPE_TIMEOUT", 10*time.Second),`)
	assert.Contains(t, cfg, `.Require("STRIPE_BASE_URL")`)
	src := read("apps/api/payments/stripe.go")
	assert.Contains(t, src, "func NewStripe(cfg Config) Charger {\n\treturn &Stripe{base: cfg.StripeBaseURL, http: &http.Client{Timeout: cfg.StripeTimeout}}")
	assert.Contains(t, src, "func (a *Stripe) do(ctx context.Context, method, path string, in, out any) error {")
	assert.Contains(t, read("apps/api/.env.example"), "PAYMENTS_STRIPE_BASE_URL= # required\nPAYMENTS_STRIPE_TIMEOUT=10s\n")
	assert.Contains(t, read("apps/api/payments/module.go"), "Providers:   []any{NewService, NewConfig, NewStripe}")
	assert.Contains(t, strings.Join(p.Notes, "\n"), "created the Charger port")
	count := map[string]int{}
	for _, path := range paths(p) {
		count[path]++
	}
	assert.Equal(t, 1, count["apps/api/payments/module.go"], "a file edited twice is written and reported once")
}

func TestAdapterRefusals(t *testing.T) {
	root, ctx := adapterWorkspace(t, "")
	run(t, ctx, "mobile-app", Options{Name: "phone"})
	run(t, ctx, "app", Options{Name: "old"})
	run(t, ctx, "module", Options{Name: "notify", Project: "old"})
	mainGo := filepath.Join(root, "apps/old/cmd/old/main.go")
	src, err := os.ReadFile(mainGo)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(mainGo, []byte(strings.Replace(string(src), "\tEnv config.Source\n", "", 1)), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "apps/api/notify/bad.go"), []byte("package notify\n\nimport \"io\"\n\ntype Clock struct{}\n\ntype Sink interface {\n\tio.Writer\n}\n"), 0o644))

	tests := []struct {
		name string
		opts Options
		want string
	}{
		{"no port", Options{Name: "x", Project: "api", Module: "notify"}, "--port is required"},
		{"unexported port", Options{Name: "x", Project: "api", Module: "notify", Port: "mailer"}, "must be an exported Go identifier"},
		{"repository", Options{Name: "x", Project: "api", Module: "notify", Port: "Repository"}, "garmi g repository notify"},
		{"adapter named like the port", Options{Name: "mailer", Project: "api", Module: "notify", Port: "Mailer"}, "not after the port Mailer"},
		{"port is not an interface", Options{Name: "x", Project: "api", Module: "notify", Port: "Clock"}, "Clock is declared in apps/api/notify but is not an interface"},
		{"embedded interface", Options{Name: "x", Project: "api", Module: "notify", Port: "Sink"}, "Sink embeds io.Writer; list its methods"},
		{"mobile app", Options{Name: "x", Project: "phone", Module: "notify", Port: "Mailer"}, "phone is a mobile app"},
		{"http without Env", Options{Name: "x", Project: "old", Module: "notify", Port: "Mailer", HTTP: true}, "has no `Env config.Source` field"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gen, _ := Lookup("adapter")
			_, err := gen.Run(ctx(), tc.opts)
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

// TestAdapterCompiles builds and tests stub and HTTP adapters, wired to a
// service that takes the port, with the go command.
func TestAdapterCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code with the go command")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not on PATH")
	}
	repo, err := filepath.Abs("../..")
	require.NoError(t, err)
	root, ctx := adapterWorkspace(t, repo)
	run(t, ctx, "module", Options{Name: "payments", Project: "api"})
	run(t, ctx, "app", Options{Name: "web", Kind: "web"})
	run(t, ctx, "module", Options{Name: "notify", Project: "web"})
	for _, o := range []Options{
		{Name: "smtp", Project: "api", Module: "notify", Port: "Mailer"},
		{Name: "stripe", Project: "api", Module: "payments", Port: "Charger", HTTP: true},
		{Name: "paypal", Project: "api", Module: "payments", Port: "Refunder", HTTP: true},
		{Name: "webhook", Project: "web", Module: "notify", Port: "Notifier", HTTP: true},
	} {
		plan := run(t, ctx, "adapter", o)
		_, _, err := ApplyAll(root, &Plan{After: plan.After}, false, false, ctx().Now)
		require.NoError(t, err)
	}
	// A service that depends on the port is wired to the adapter.
	require.NoError(t, os.WriteFile(filepath.Join(root, "apps/api/notify/welcome.go"), []byte("package notify\n\ntype Welcome struct{ m Mailer }\n\nfunc NewWelcome(m Mailer) *Welcome { return &Welcome{m: m} }\n"), 0o644))
	mod := filepath.Join(root, "apps/api/notify/module.go")
	src, err := os.ReadFile(mod)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(mod, []byte(strings.Replace(string(src), "NewSmtp}", "NewSmtp, NewWelcome}", 1)), 0o644))
	p := run(t, ctx, "wire", Options{Project: "api"})
	assert.Contains(t, string(p.Ops[0].Content), "notifyWelcome := notify.NewWelcome(notifyMailer)")

	for _, dir := range []string{"apps/api", "apps/web"} {
		for _, args := range [][]string{{"vet", "./..."}, {"test", "./..."}} {
			cmd := exec.Command(goBin, args...)
			cmd.Dir = filepath.Join(root, dir)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s: go %v: %s", dir, args, out)
		}
	}
}
