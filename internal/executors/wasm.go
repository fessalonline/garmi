package executors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/pkg/gox"
)

// ErrTinyGoNotAvailable is returned when the tinygo compiler is missing.
var ErrTinyGoNotAvailable = errors.New("TinyGo is not available: WASM islands are compiled with TinyGo; install it from https://tinygo.org/getting-started/install/ and make sure `tinygo` is on PATH (standard Go WASM output is not a substitute)")

// IslandsDir is where island packages live in a web app.
const IslandsDir = "islands"

// WasmOutDir receives <island>.wasm and wasm_exec.js.
const WasmOutDir = "dist/wasm"

// WasmBuild compiles every island (islands/<name>, a main package) with
// `tinygo build -target wasm` into dist/wasm/<name>.wasm and copies
// TinyGo's wasm_exec.js glue next to them; pkg/mvc serves that directory at
// /_garmi/islands/.
//
// Options: islands (comma-separated names; default every islands/<name>),
// opt (TinyGo -opt level, default "z").
type WasmBuild struct{}

// Name implements scheduler.Executor.
func (WasmBuild) Name() string { return "wasm-build" }

// Islands lists the island names of a project directory.
func Islands(projectDir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(projectDir, IslandsDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && gox.IsIdentifier(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// tinygoVersion returns `tinygo version` output, part of the cache key.
func tinygoVersion(ctx context.Context) (string, error) {
	if _, err := LookPath("tinygo"); err != nil {
		return "", ErrTinyGoNotAvailable
	}
	out, err := exec.CommandContext(ctx, "tinygo", "version").Output()
	if err != nil {
		return "", fmt.Errorf("tinygo version: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Prepare implements scheduler.Executor.
func (WasmBuild) Prepare(ctx context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	names, err := selectIslands(t)
	if err != nil {
		return scheduler.Invocation{}, err
	}
	v, err := tinygoVersion(ctx)
	if err != nil {
		return scheduler.Invocation{}, err
	}
	return scheduler.Invocation{Command: "tinygo", Args: append([]string{"build", "-target", "wasm", "-opt", t.Option("opt", "z")}, names...),
		Dir: t.Project.Rel, Extra: []string{v}}, nil
}

func selectIslands(t *scheduler.Task) ([]string, error) {
	all, err := Islands(t.Project.Dir)
	if err != nil {
		return nil, err
	}
	names := all
	if sel := t.Option("islands", ""); sel != "" {
		names = nil
		for _, n := range strings.Split(sel, ",") {
			n = strings.TrimSpace(n)
			if !contains(all, n) {
				return nil, fmt.Errorf("wasm-build: island %q not found in %s/%s (islands: %s)", n, t.Project.Rel, IslandsDir, strings.Join(all, ", "))
			}
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("wasm-build: %s has no islands; create one with `garmi g wasm-component <name> -p %s`", t.Project.Rel, t.Project.Name)
	}
	return names, nil
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Execute implements scheduler.Executor.
func (WasmBuild) Execute(ctx context.Context, t *scheduler.Task, inv scheduler.Invocation, out io.Writer) error {
	names, err := selectIslands(t)
	if err != nil {
		return err
	}
	return BuildIslands(ctx, t.Project.Dir, names, t.Option("opt", "z"), out)
}

// BuildIslands compiles the named islands of the project at dir.
func BuildIslands(ctx context.Context, dir string, names []string, opt string, out io.Writer) error {
	if _, err := LookPath("tinygo"); err != nil {
		return ErrTinyGoNotAvailable
	}
	outDir := filepath.Join(dir, filepath.FromSlash(WasmOutDir))
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	for _, n := range names {
		target := filepath.ToSlash(filepath.Join(WasmOutDir, n+".wasm"))
		if err := runCmd(ctx, dir, out, "tinygo", "build", "-target", "wasm", "-opt", opt, "-no-debug", "-o", target, "./"+IslandsDir+"/"+n); err != nil {
			return err
		}
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(target))); err == nil {
			fmt.Fprintf(out, "island %s: %s (%d KiB)\n", n, target, (info.Size()+1023)/1024)
		}
	}
	root, err := exec.CommandContext(ctx, "tinygo", "env", "TINYGOROOT").Output()
	if err != nil {
		return fmt.Errorf("tinygo env TINYGOROOT: %w", err)
	}
	glue, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), "targets", "wasm_exec.js"))
	if err != nil {
		return fmt.Errorf("reading TinyGo's wasm_exec.js: %w", err)
	}
	return os.WriteFile(filepath.Join(outDir, "wasm_exec.js"), glue, 0o644)
}
