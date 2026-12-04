package cli

import (
	"encoding/json"
	"fmt"

	"github.com/fessalonline/garmi/internal/cli/command"
	"github.com/fessalonline/garmi/internal/workspace"
)

func newAffectedCommand(g *globals) *command.Command {
	var base string
	var explain, asJSON bool
	cmd := &command.Command{
		Use:   "affected",
		Short: "List projects affected by changes since a base ref",
		Long: `Affected diffs the working tree against the merge base of --base and HEAD
(including untracked files), maps changed files to their owning projects, and
adds every transitive dependent. --explain prints why each project was selected.`,
		Args: command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			ws, gr, err := g.loadGraph()
			if err != nil {
				return err
			}
			changed, err := workspace.GitChanges(cmd.Context(), nil, ws.Root, base)
			if err != nil {
				return err
			}
			res := workspace.ComputeAffected(ws, gr, changed)
			w := out(cmd)
			if asJSON {
				b, err := json.MarshalIndent(res, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(w, string(b))
				return nil
			}
			if len(res) == 0 {
				fmt.Fprintf(w, "no projects affected (%d changed file(s) since %s)\n", len(changed), base)
				return nil
			}
			for _, a := range res {
				if explain {
					fmt.Fprintf(w, "%s: %s\n", a.Project, a.Reason())
				} else {
					fmt.Fprintln(w, a.Project)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&base, "base", "main", "base git ref")
	cmd.Flags().BoolVar(&explain, "explain", false, "explain why each project is affected")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}
