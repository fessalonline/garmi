// Package executors implements the built-in task executors: go-build,
// go-test, ssr-build, graphql-gen, typecheck, wasm-build and dev-serve.
package executors

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/fessalonline/garmi/internal/scheduler"
)

// Tool is an external code generator Garmi can invoke.
type Tool struct {
	// Binary is the executable name looked up on PATH.
	Binary string
	// Package is the Go package path for `go run pkg@version`.
	Package string
	// Version is the pinned version (gqlgen, qtc and templ are also recorded as
	// tools in garmi's go.mod; Air is only run with `go run`).
	Version string
}

// Pinned tool versions.
var (
	ToolGqlgen = Tool{Binary: "gqlgen", Package: "github.com/99designs/gqlgen", Version: "v0.17.98"}
	ToolQtc    = Tool{Binary: "qtc", Package: "github.com/valyala/quicktemplate/qtc", Version: "v1.8.0"}
	ToolTempl  = Tool{Binary: "templ", Package: "github.com/a-h/templ/cmd/templ", Version: "v0.3.1118"}
	ToolAir    = Tool{Binary: "air", Package: "github.com/air-verse/air", Version: "v1.67.4"}
)

// ErrGoNotAvailable is returned when the go command is missing.
var ErrGoNotAvailable = errors.New("go toolchain not available: install Go 1.24+ from https://go.dev/dl and make sure `go` is on PATH")

// LookPath is exec.LookPath, replaceable in tests.
var LookPath = exec.LookPath

// ToolCacheDir returns the directory that holds pinned tool builds
// (<user cache dir>/garmi/tools), replaceable in tests.
var ToolCacheDir = func() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "garmi", "tools"), nil
}

// cached returns the path of the pinned build made by Ensure, if it exists.
func (t Tool) cached() (string, bool) {
	dir, err := ToolCacheDir()
	if err != nil {
		return "", false
	}
	p := filepath.Join(dir, t.Binary+"@"+t.Version, t.Binary+exeSuffix())
	if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
		return p, true
	}
	return p, false
}

// Command returns how to invoke the tool: the binary on PATH if present, then
// a pinned build made by Ensure, otherwise `go run <package>@<version>`
// (which needs the go command and asks the module proxy on every start).
func (t Tool) Command() ([]string, error) {
	if p, err := LookPath(t.Binary); err == nil {
		return []string{p}, nil
	}
	if p, ok := t.cached(); ok {
		return []string{p}, nil
	}
	if _, err := LookPath("go"); err != nil {
		return nil, fmt.Errorf("%s is not on PATH and %w", t.Binary, ErrGoNotAvailable)
	}
	return []string{"go", "run", t.Package + "@" + t.Version}, nil
}

// Ensure returns a command that runs the tool without going through
// `go run`: the binary on PATH, or the pinned build in ToolCacheDir, which it
// installs with `go install <package>@<version>` the first time. Use it for
// tools that are started repeatedly, such as Air, so only the first start
// needs the network.
func (t Tool) Ensure(ctx context.Context, out io.Writer) ([]string, error) {
	if p, err := LookPath(t.Binary); err == nil {
		return []string{p}, nil
	}
	p, err := t.install(ctx, out)
	if err != nil {
		return nil, err
	}
	return []string{p}, nil
}

// install returns the pinned build in ToolCacheDir, building it with
// `go install <package>@<version>` the first time. It never looks at PATH.
func (t Tool) install(ctx context.Context, out io.Writer) (string, error) {
	p, ok := t.cached()
	if ok {
		return p, nil
	}
	if p == "" {
		return "", fmt.Errorf("%s: no user cache directory to install it into", t.Describe())
	}
	if _, err := LookPath("go"); err != nil {
		return "", fmt.Errorf("%s is not installed and %w", t.Binary, ErrGoNotAvailable)
	}
	fmt.Fprintf(out, "installing %s into %s (first run only)\n", t.Describe(), filepath.Dir(p))
	cmd := exec.CommandContext(ctx, "go", "install", t.Package+"@"+t.Version)
	cmd.Env = append(os.Environ(), "GOBIN="+filepath.Dir(p))
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = io.MultiWriter(out, &log), io.MultiWriter(out, &log)
	if err := cmd.Run(); err != nil {
		return "", &installError{tool: t, err: err, output: log.String()}
	}
	if _, ok := t.cached(); !ok {
		return "", fmt.Errorf("installing %s: %s was not created", t.Describe(), p)
	}
	return p, nil
}

// installError is a failed `go install`; output is what the go command
// printed.
type installError struct {
	tool   Tool
	err    error
	output string
}

func (e *installError) Error() string {
	return fmt.Sprintf("installing %s: %v", e.tool.Describe(), e.err)
}
func (e *installError) Unwrap() error { return e.err }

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
		GoBuild{}, GoTest{}, SSRBuild{}, GraphQLGen{}, Typecheck{}, WasmBuild{}, DevServe{}, MobileBuild{},
	)
}
