package executors

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/fessalonline/garmi/internal/graphqlts"
	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/workspace"
	"github.com/fessalonline/garmi/pkg/yaml"
)

// GraphQLGen runs `gqlgen generate` in the project (gqlgen from PATH, or the
// pinned version through `go run`), then writes TypeScript client types for
// the schema to graph/client/types.ts.
//
// Options: config (default "gqlgen.yml"), tsOut (default
// "graph/client/types.ts"; "" disables the TypeScript types).
type GraphQLGen struct{}

// Name implements scheduler.Executor.
func (GraphQLGen) Name() string { return "graphql-gen" }

// Prepare implements scheduler.Executor.
func (GraphQLGen) Prepare(_ context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	cfg := t.Option("config", "gqlgen.yml")
	if _, err := os.Stat(filepath.Join(t.Project.Dir, cfg)); err != nil {
		return scheduler.Invocation{}, fmt.Errorf("graphql-gen: %s/%s not found; scaffold it with `garmi g graphql <name> -p %s`", t.Project.Rel, cfg, t.Project.Name)
	}
	return scheduler.Invocation{Command: ToolGqlgen.Describe(), Args: []string{"generate", "--config", cfg}, Dir: t.Project.Rel,
		Extra: []string{"ts:" + t.Option("tsOut", "graph/client/types.ts")}}, nil
}

// Execute implements scheduler.Executor.
func (GraphQLGen) Execute(ctx context.Context, t *scheduler.Task, inv scheduler.Invocation, out io.Writer) error {
	argv, err := ToolGqlgen.Command()
	if err != nil {
		return err
	}
	if err := runCmd(ctx, inv.AbsDir(t), out, append(argv, inv.Args...)...); err != nil {
		return err
	}
	tsOut := t.Option("tsOut", "graph/client/types.ts")
	if tsOut == "" {
		return nil
	}
	return WriteGraphQLTypes(t.Project.Dir, t.Option("config", "gqlgen.yml"), tsOut, out)
}

// WriteGraphQLTypes writes TypeScript types for the schema files that the
// gqlgen config at cfg (relative to dir) lists.
func WriteGraphQLTypes(dir, cfg, tsOut string, out io.Writer) error {
	b, err := os.ReadFile(filepath.Join(dir, cfg))
	if err != nil {
		return err
	}
	var conf struct {
		Schema []string `yaml:"schema"`
	}
	if err := yaml.Unmarshal(b, &conf); err != nil {
		return fmt.Errorf("%s: %w", cfg, err)
	}
	if len(conf.Schema) == 0 {
		conf.Schema = []string{"schema.graphql"}
	}
	files, err := workspace.Glob(dir, conf.Schema)
	if err != nil {
		return err
	}
	srcs := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return err
		}
		srcs[f] = string(b)
	}
	ts, err := graphqlts.Generate(srcs)
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, filepath.FromSlash(tsOut))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(dst, []byte(ts), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %s (%d schema file(s))\n", tsOut, len(files))
	return nil
}
