package executors

import (
	"context"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/fessalonline/garmi/internal/scheduler"
)

// GoBuild runs `go build -trimpath -o <output> <main>` in the project.
//
// Options: main (default "."), output (default "dist/<project>"; "" compiles
// without writing a binary, e.g. for libraries with main "./..."), tags,
// ldflags, buildmode (e.g. c-shared for FFI libraries; needs cgo).
type GoBuild struct{}

// Name implements scheduler.Executor.
func (GoBuild) Name() string { return "go-build" }

// Prepare implements scheduler.Executor.
func (GoBuild) Prepare(ctx context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	if t.Project.GoModule == "" {
		return scheduler.Invocation{}, fmt.Errorf("go-build: project %s has no go.mod", t.Project.Name)
	}
	id, err := goToolchainID(ctx)
	if err != nil {
		return scheduler.Invocation{}, err
	}
	output := t.Option("output", path.Join("dist", t.Project.Name+exeSuffix()))
	if strings.HasPrefix(output, "/") || strings.Contains(output, "..") {
		return scheduler.Invocation{}, fmt.Errorf("go-build: output %q must be inside the project", output)
	}
	// -buildvcs=false: Go would otherwise stamp the git revision and dirty
	// state into binaries, an input the cache key does not cover; a cache hit
	// after a commit would restore a binary stamped with the old revision.
	// Stamp versions explicitly with ldflags (-X) instead.
	args := []string{"build", "-trimpath", "-buildvcs=false"}
	if tags := t.Option("tags", ""); tags != "" {
		args = append(args, "-tags", tags)
	}
	if bm := t.Option("buildmode", ""); bm != "" {
		args = append(args, "-buildmode="+bm)
	}
	if ld := t.Option("ldflags", ""); ld != "" {
		args = append(args, "-ldflags", ld)
	}
	if output != "" {
		args = append(args, "-o", output)
	}
	args = append(args, t.Option("main", "."))
	return scheduler.Invocation{Command: "go", Args: args, Dir: t.Project.Rel, Extra: []string{id}}, nil
}

// Execute implements scheduler.Executor.
func (GoBuild) Execute(ctx context.Context, t *scheduler.Task, inv scheduler.Invocation, out io.Writer) error {
	return runCmd(ctx, inv.AbsDir(t), out, append([]string{inv.Command}, inv.Args...)...)
}
