package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/mfessal/garmi/internal/generators"
)

func newGenerateCommand(g *globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "generate",
		Aliases: []string{"g"},
		Short:   "Run a code generator",
	}
	type spec struct {
		use   string
		args  cobra.PositionalArgs
		flags func(*cobra.Command, *generators.Options)
	}
	projectFlag := func(c *cobra.Command, o *generators.Options) {
		c.Flags().StringVarP(&o.Project, "project", "p", "", "target project (defaults to the only project)")
	}
	moduleFlag := func(c *cobra.Command, o *generators.Options) {
		c.Flags().StringVarP(&o.Module, "module", "m", "", "target feature module")
	}
	specs := map[string]spec{
		"app": {"app <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			c.Flags().StringVar(&o.Kind, "kind", "api", "project kind: api, web or lib (libs/<name>)")
			c.Flags().StringVar(&o.ModulePath, "module-path", "", "Go module path (default <workspace>/apps/<name> or <workspace>/libs/<name>)")
		}},
		"module": {"module <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			c.Flags().BoolVar(&o.WithRepository, "with-repository", false, "scaffold a sqlc repository and a UnitOfWork-aware service")
		}},
		"controller": {"controller <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			moduleFlag(c, o)
		}},
		"service": {"service <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			moduleFlag(c, o)
		}},
		"page": {"page <path>", cobra.ExactArgs(1), projectFlag},
		"repository": {"repository <module>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			c.Flags().StringVar(&o.Engine, "engine", "sqlc", "persistence engine: sqlc (default), ent or gorm")
		}},
		"migration":      {"migration <name>", cobra.ExactArgs(1), projectFlag},
		"wire":           {"wire", cobra.NoArgs, projectFlag},
		"graphql":        {"graphql <name>", cobra.ExactArgs(1), projectFlag},
		"wasm-component": {"wasm-component <name>", cobra.ExactArgs(1), projectFlag},
	}
	for _, gen := range generators.All() {
		s, ok := specs[gen.Name]
		if !ok {
			continue // e.g. "workspace" is exposed as `garmi new`
		}
		gen := gen
		var o generators.Options
		var dryRun, force bool
		sub := &cobra.Command{
			Use:   s.use,
			Short: gen.Short,
			Args:  s.args,
			RunE: func(cmd *cobra.Command, args []string) error {
				ws, err := g.load()
				if err != nil {
					return err
				}
				if len(args) > 0 {
					o.Name = args[0]
				}
				plan, err := gen.Run(&generators.Context{Root: ws.Root, Workspace: ws, Now: time.Now}, o)
				if err != nil {
					return err
				}
				return applyPlan(cmd, ws.Root, plan, dryRun, force)
			},
		}
		s.flags(sub, &o)
		sub.Flags().BoolVar(&dryRun, "dry-run", false, "print the files that would be written")
		sub.Flags().BoolVar(&force, "force", false, "overwrite existing files that differ")
		cmd.AddCommand(sub)
	}
	return cmd
}

func applyPlan(cmd *cobra.Command, root string, plan *generators.Plan, dryRun, force bool) error {
	res, err := generators.Apply(root, plan, dryRun, force)
	if err != nil {
		return err
	}
	w := out(cmd)
	prefix := ""
	if dryRun {
		prefix = "(dry run) "
	}
	for _, p := range res.Created {
		fmt.Fprintf(w, "%sCREATE %s\n", prefix, p)
	}
	for _, p := range res.Updated {
		fmt.Fprintf(w, "%sUPDATE %s\n", prefix, p)
	}
	for _, p := range res.Overwritten {
		fmt.Fprintf(w, "%sOVERWRITE %s\n", prefix, p)
	}
	for _, p := range res.Unchanged {
		fmt.Fprintf(w, "%sUNCHANGED %s\n", prefix, p)
	}
	for _, n := range plan.Notes {
		fmt.Fprintf(w, "note: %s\n", n)
	}
	return nil
}
