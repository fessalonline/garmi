// Package executors implements the built-in task executors: go-build,
// go-test, ssr-build, graphql-gen and typecheck.
package executors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	"github.com/mfessal/garmi/internal/scheduler"
)

// Tool is an external code generator Garmi can invoke.
type Tool struct {
	// Binary is the executable name looked up on PATH.
	Binary string
	// Package is the Go package path for `go run pkg@version`.
	Package string
	// Version is the pinned version (also recorded as a tool in garmi's go.mod).
	Version string
}

// Pinned tool versions.
var (
	ToolGqlgen = Tool{Binary: "gqlgen", Package: "github.com/99designs/gqlgen", Version: "v0.17.98"}
	ToolQtc    = Tool{Binary: "qtc", Package: "github.com/valyala/quicktemplate/qtc", Version: "v1.8.0"}
	ToolTempl  = Tool{Binary: "templ", Package: "github.com/a-h/templ/cmd/templ", Version: "v0.3.1118"}
)

// ErrGoNotAvailable is returned when the go command is missing.
var ErrGoNotAvailable = errors.New("go toolchain not available: install Go 1.24+ from https://go.dev/dl and make sure `go` is on PATH")

// LookPath is exec.LookPath, replaceable in tests.
var LookPath = exec.LookPath

// Command returns how to invoke the tool: the binary on PATH if present,
// otherwise `go run <package>@<version>` (which needs the go command).
func (t Tool) Command() ([]string, error) {
	if p, err := LookPath(t.Binary); err == nil {
		return []string{p}, nil
	}
	if _, err := LookPath("go"); err != nil {
		return nil, fmt.Errorf("%s is not on PATH and %w", t.Binary, ErrGoNotAvailable)
	}
	return []string{"go", "run", t.Package + "@" + t.Version}, nil
}

// Describe returns the command as a string for cache keys and logs; it uses
// the bare binary name so keys do not depend on install paths.
func (t Tool) Describe() string { return t.Binary + "@" + t.Version }

var (
	goEnvOnce sync.Once
	goEnv     string
	goEnvErr  error
)

// goToolchainID returns "go1.x.y GOOS/GOARCH", part of Go task cache keys.
func goToolchainID(ctx context.Context) (string, error) {
	goEnvOnce.Do(func() {
		if _, err := LookPath("go"); err != nil {
			goEnvErr = ErrGoNotAvailable
			return
		}
		out, err := exec.CommandContext(ctx, "go", "env", "GOVERSION", "GOOS", "GOARCH", "CGO_ENABLED").Output()
		if err != nil {
			goEnvErr = fmt.Errorf("go env: %w", err)
			return
		}
		goEnv = strings.Join(strings.Fields(string(out)), " ")
	})
	return goEnv, goEnvErr
}

// runCmd runs a command in dir, streaming stdout and stderr to out.
func runCmd(ctx context.Context, dir string, out io.Writer, argv ...string) error {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.Env = os.Environ()
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", strings.Join(argv, " "), err)
	}
	return nil
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// Default returns a registry with every built-in executor.
func Default() *scheduler.Registry {
	return scheduler.NewRegistry(
		GoBuild{}, GoTest{}, SSRBuild{}, GraphQLGen{}, Typecheck{},
		Unavailable{ExecName: "dev-serve", Reason: "the dev-serve executor (Air, SSE HMR, WASM watcher) arrives in Phase 3"},
		Unavailable{ExecName: "wasm-build", Reason: "the wasm-build executor (TinyGo islands) arrives in Phase 3"},
	)
}

// Unavailable is a registered executor that is not implemented yet; it fails
// with an explanation instead of an "unknown executor" error.
type Unavailable struct {
	ExecName string
	Reason   string
}

// Name implements scheduler.Executor.
func (u Unavailable) Name() string { return u.ExecName }

// Prepare implements scheduler.Executor.
func (u Unavailable) Prepare(context.Context, *scheduler.Task) (scheduler.Invocation, error) {
	return scheduler.Invocation{}, fmt.Errorf("executor %s is not available: %s", u.ExecName, u.Reason)
}

// Execute implements scheduler.Executor.
func (u Unavailable) Execute(context.Context, *scheduler.Task, scheduler.Invocation, io.Writer) error {
	return fmt.Errorf("executor %s is not available: %s", u.ExecName, u.Reason)
}
