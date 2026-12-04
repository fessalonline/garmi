package cli

import (
	"fmt"
	"strings"

	"github.com/fessalonline/garmi/internal/cli/command"
	"github.com/fessalonline/garmi/internal/workspace"
)

func newGraphCommand(g *globals) *command.Command {
	var dot, asJSON, validate bool
	cmd := &command.Command{
		Use:   "graph",
		Short: "Show or validate the project dependency graph",
		Long: `Graph prints the project graph declared in project.yaml files (ASCII by
default). --validate additionally analyzes go list, go mod graph and package.json
dependencies and fails on cycles or on edges missing from project.yaml.`,
		Args: command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			ws, err := g.load()
			if err != nil {
				return err
			}
			if validate {
				rep, err := workspace.Validate(cmd.Context(), ws, workspace.ToolAnalyzer{})
				if err != nil {
					return err
				}
				if err := rep.Err(); err != nil {
					return err
				}
				fmt.Fprintf(out(cmd), "graph valid: %d project(s), no cycles, every inferred dependency is declared\n", len(ws.Projects))
				return nil
			}
			gr, err := workspace.NewGraph(ws)
			if err != nil {
				return err
			}
			return printGraph(cmd, gr, dot, asJSON)
		},
	}
	cmd.Flags().BoolVar(&dot, "dot", false, "print Graphviz DOT")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	cmd.Flags().BoolVar(&validate, "validate", false, "fail on cycles and on dependencies missing from project.yaml")
	for _, rev := range []bool{false, true} {
		rev := rev
		use, short := "deps <project>", "List the transitive dependencies of a project"
		if rev {
			use, short = "rdeps <project>", "List the projects that transitively depend on a project"
		}
		cmd.AddCommand(&command.Command{
			Use:   use,
			Short: short,
			Args:  command.ExactArgs(1),
			RunE: func(cmd *command.Command, args []string) error {
				ws, gr, err := g.loadGraph()
				if err != nil {
					return err
				}
				if _, err := ws.MustProject(args[0]); err != nil {
					return err
				}
				list := gr.TransitiveDeps(args[0])
				if rev {
					list = gr.TransitiveDependents(args[0])
				}
				if len(list) > 0 {
					fmt.Fprintln(out(cmd), strings.Join(list, "\n"))
				}
				return nil
			},
		})
	}
	return cmd
}

func printGraph(cmd *command.Command, gr *workspace.Graph, dot, asJSON bool) error {
	switch {
	case dot:
		fmt.Fprint(out(cmd), gr.DOT())
	case asJSON:
		b, err := gr.JSON()
		if err != nil {
			return err
		}
		fmt.Fprintln(out(cmd), string(b))
	default:
		fmt.Fprint(out(cmd), gr.ASCII())
	}
	return nil
}
