// Package doctor checks the toolchains Garmi depends on.
package doctor

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/fessalonline/garmi/internal/executors"
	"github.com/fessalonline/garmi/pkg/tsmap"
)

// Status of a check.
type Status string

// Check statuses.
const (
	OK      Status = "ok"
	Warn    Status = "warn"
	Missing Status = "missing"
	Fail    Status = "fail"
)

// Result is the outcome of one check.
type Result struct {
	Name     string
	Status   Status
	Version  string
	Detail   string
	Required bool
}

// Prober runs a program and returns its combined output; it returns
// exec.ErrNotFound (wrapped) when the program is not installed.
type Prober interface {
	LookPath(name string) (string, error)
	Output(ctx context.Context, name string, args ...string) (string, error)
}

// ExecProber uses the real system.
type ExecProber struct{}

// LookPath implements Prober.
func (ExecProber) LookPath(name string) (string, error) { return exec.LookPath(name) }

// Output implements Prober.
func (ExecProber) Output(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

type check struct {
	name     string
	bin      string
	args     []string
	required bool
	hint     string
	// tool, when set, falls back to `go run pkg@version` if bin is missing.
	tool *executors.Tool
	// minGo checks a minimum Go version.
	minGo string
	// custom replaces the binary probe.
	custom func(ctx context.Context, p Prober) Result
}

func checks() []check {
	return []check{
		{name: "Go", bin: "go", args: []string{"env", "GOVERSION"}, required: true, minGo: "1.24",
			hint: "install Go 1.24+ from https://go.dev/dl"},
		{name: "git", bin: "git", args: []string{"--version"}, required: true,
			hint: "install git; `garmi affected` uses git diff"},
		{name: "TinyGo", bin: "tinygo", args: []string{"version"},
			hint: "needed for WASM islands (wasm-build): https://tinygo.org/getting-started/install/"},
		{name: "gqlgen", bin: "gqlgen", args: []string{"version"}, tool: &executors.ToolGqlgen,
			hint: "used by graphql-gen"},
		{name: "qtc (quicktemplate)", bin: "qtc", args: []string{"-help"}, tool: &executors.ToolQtc,
			hint: "used by ssr-build for engine: quicktemplate pages"},
		{name: "templ", bin: "templ", args: []string{"version"}, tool: &executors.ToolTempl,
			hint: "used by ssr-build for engine: templ pages"},
		{name: "Air", bin: "air", args: []string{"-v"}, tool: &executors.ToolAir,
			hint: "live reload for `garmi run serve`"},
		{name: "Node.js", bin: "node", args: []string{"--version"},
			hint: "hosts the TypeScript 7.1 API for `script: ts` pages: https://nodejs.org"},
		{name: "TypeScript 7.1 (tsgo)", custom: checkTypeScript},
		{name: "sqlc", bin: "sqlc", args: []string{"version"},
			hint: "regenerates sqlc repositories: go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest"},
		{name: "Claude Code", bin: "claude", args: []string{"--version"}, hint: "AI target claude: https://claude.com/claude-code"},
		{name: "Cursor CLI", bin: "cursor", args: []string{"--version"}, hint: "AI target cursor"},
		{name: "Codex CLI", bin: "codex", args: []string{"--version"}, hint: "AI target codex"},
		{name: "GitHub CLI (Copilot)", bin: "gh", args: []string{"--version"}, hint: "AI target copilot"},
	}
}

// Run executes every check, mobile prerequisites included.
func Run(ctx context.Context, p Prober) []Result {
	var out []Result
	for _, c := range checks() {
		out = append(out, run(ctx, p, c))
	}
	return append(out, Mobile(ctx, MobileEnv(), "")...)
}

// MobileEnv is the system view for mobile checks; replaceable in tests.
var MobileEnv = executors.SystemMobileEnv

// Mobile reports mobile prerequisites for platform ("ios", "android" or ""
// for both). They are optional: a missing one is reported with the fix,
// never as a failure of `garmi doctor`.
func Mobile(ctx context.Context, env executors.MobileEnv, platform string) []Result {
	var out []Result
	for _, c := range env.Checks(ctx, platform) {
		r := Result{Name: "mobile: " + c.Name, Version: c.Version, Detail: c.Detail, Status: OK}
		if c.Err != nil {
			r.Status, r.Detail = Missing, c.Err.Error()
			if c.Advisory {
				r.Status = Warn
			}
		}
		out = append(out, r)
	}
	return out
}

var firstVersion = regexp.MustCompile(`v?\d+\.\d+(\.\d+)?[^\s,]*`)

// LocateTypeScript finds TypeScript 7.1 from the current directory;
// replaceable in tests.
var LocateTypeScript = func() (version, dir string, err error) {
	tc, err := tsmap.Locate(".", "/")
	if err != nil {
		return "", "", err
	}
	return tc.Version, tc.TypeScriptDir, nil
}

func checkTypeScript(context.Context, Prober) Result {
	r := Result{Name: "TypeScript 7.1 (tsgo)"}
	v, dir, err := LocateTypeScript()
	if err != nil {
		r.Status, r.Detail = Missing, "only for `script: ts` pages; "+err.Error()
		return r
	}
	r.Status, r.Version, r.Detail = OK, v, dir
	return r
}

func run(ctx context.Context, p Prober, c check) Result {
	if c.custom != nil {
		return c.custom(ctx, p)
	}
	r := Result{Name: c.Name(), Required: c.required}
	if _, err := p.LookPath(c.bin); err != nil {
		if c.tool != nil {
			if _, goErr := p.LookPath("go"); goErr == nil {
				r.Status, r.Version = OK, c.tool.Version
				r.Detail = fmt.Sprintf("not on PATH; will run pinned `go run %s@%s`", c.tool.Package, c.tool.Version)
				return r
			}
		}
		r.Status = Missing
		if c.required {
			r.Status = Fail
		}
		r.Detail = c.hint
		return r
	}
	out, err := p.Output(ctx, c.bin, c.args...)
	if v := firstVersion.FindString(out); v != "" {
		r.Version = v
	}
	if err != nil && r.Version == "" {
		r.Status, r.Detail = Warn, fmt.Sprintf("installed but `%s %s` failed: %v", c.bin, strings.Join(c.args, " "), err)
		return r
	}
	r.Status = OK
	if c.minGo != "" {
		if !atLeast(strings.TrimPrefix(out, "go"), c.minGo) {
			r.Status, r.Detail = Fail, fmt.Sprintf("Go %s found; %s", out, c.hint)
		}
	}
	return r
}

// Name is the display name.
func (c check) Name() string { return c.name }

// atLeast compares dotted versions numerically ("1.26.0" >= "1.24").
func atLeast(have, want string) bool {
	h, w := strings.Split(have, "."), strings.Split(want, ".")
	for i := 0; i < len(w); i++ {
		var hv int
		if i < len(h) {
			hv = leadingInt(h[i])
		}
		wv, _ := strconv.Atoi(w[i])
		if hv != wv {
			return hv > wv
		}
	}
	return true
}

// Print writes a report and returns false if a required check failed.
func Print(w io.Writer, results []Result) bool {
	ok := true
	for _, r := range results {
		mark := map[Status]string{OK: "✓", Warn: "!", Missing: "-", Fail: "✗"}[r.Status]
		line := fmt.Sprintf("%s %-38s %-8s", mark, r.Name, r.Status)
		if r.Version != "" {
			line += " " + r.Version
		}
		if r.Detail != "" {
			line += "  (" + r.Detail + ")"
		}
		fmt.Fprintln(w, strings.TrimRight(line, " "))
		if r.Status == Fail {
			ok = false
		}
	}
	return ok
}

func leadingInt(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	v, _ := strconv.Atoi(s[:n])
	return v
}
