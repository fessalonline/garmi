package executors

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mfessal/garmi/internal/scheduler"
)

// GraphQLGen runs `gqlgen generate` in the project (gqlgen from PATH, or the
// pinned version through `go run`).
//
// Options: config (default "gqlgen.yml").
type GraphQLGen struct{}

// Name implements scheduler.Executor.
func (GraphQLGen) Name() string { return "graphql-gen" }

// Prepare implements scheduler.Executor.
func (GraphQLGen) Prepare(_ context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	cfg := t.Option("config", "gqlgen.yml")
	if _, err := os.Stat(filepath.Join(t.Project.Dir, cfg)); err != nil {
		return scheduler.Invocation{}, fmt.Errorf("graphql-gen: %s/%s not found; create it or run `garmi g graphql` (Phase 3)", t.Project.Rel, cfg)
	}
	return scheduler.Invocation{Command: ToolGqlgen.Describe(), Args: []string{"generate", "--config", cfg}, Dir: t.Project.Rel}, nil
}

// Execute implements scheduler.Executor.
func (GraphQLGen) Execute(ctx context.Context, t *scheduler.Task, inv scheduler.Invocation, out io.Writer) error {
	argv, err := ToolGqlgen.Command()
	if err != nil {
		return err
	}
	return runCmd(ctx, inv.AbsDir(t), out, append(argv, inv.Args...)...)
}
