package cli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/fessalonline/garmi/internal/cli/command"
)

func newListCommand(g *globals) *command.Command {
	var asJSON bool
	cmd := &command.Command{
		Use:   "list",
		Short: "List projects with their tasks and dependencies",
		Args:  command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			ws, err := g.load()
			if err != nil {
				return err
			}
			type row struct {
				Name         string   `json:"name"`
				Kind         string   `json:"kind"`
				Path         string   `json:"path"`
				Tasks        []string `json:"tasks"`
				Dependencies []string `json:"dependencies"`
			}
			var rows []row
			for _, p := range ws.Projects {
				rows = append(rows, row{p.Name, p.Config.Kind, p.Rel, sortedMapKeys(p.Config.Tasks), append([]string{}, p.Config.Dependencies...)})
			}
			if asJSON {
				b, err := json.MarshalIndent(rows, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(out(cmd), string(b))
				return nil
			}
			tw := tabwriter.NewWriter(out(cmd), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "PROJECT\tKIND\tPATH\tTASKS\tDEPENDENCIES")
			for _, r := range rows {
				deps := strings.Join(r.Dependencies, ",")
				if deps == "" {
					deps = "-"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.Name, r.Kind, r.Path, strings.Join(r.Tasks, ","), deps)
			}
			return tw.Flush()
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return cmd
}

func sortedMapKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
