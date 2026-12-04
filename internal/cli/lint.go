package cli

import (
	"fmt"

	"github.com/fessalonline/garmi/internal/cli/command"
	"github.com/fessalonline/garmi/internal/lint"
)

func newLintCommand(g *globals) *command.Command {
	cmd := &command.Command{Use: "lint", Short: "Static checks for the workspace"}
	cmd.AddCommand(&command.Command{
		Use:   "boundaries",
		Short: "Enforce module boundaries of hand-written and inferred modules",
		Long: `Boundaries parses every Go package in the workspace and rejects:
  - use of a feature's symbols that its ModuleDef does not export,
  - imports of another feature's implementation packages,
  - features that use a module without listing it in ModuleDef.Imports,
  - imports of any feature from pkg/platform,
  - inferred modules whose module_gen.go or new_gen.go is missing or stale.`,
		Args: command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			ws, err := g.load()
			if err != nil {
				return err
			}
			rep, err := lint.Lint(ws)
			if err != nil {
				return err
			}
			if err := rep.Err(); err != nil {
				return err
			}
			fmt.Fprintf(out(cmd), "boundaries ok: %d package(s), %d feature module(s)\n", rep.Packages, len(rep.Features))
			return nil
		},
	})
	return cmd
}
