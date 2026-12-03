package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/mfessal/garmi/internal/generators"
)

func newNewCommand(g *globals) *cobra.Command {
	var ai, garmiPath string
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "new <directory>",
		Short: "Create a new Garmi workspace",
		Example: `  garmi new my-workspace
  garmi new my-workspace --ai=claude,cursor,copilot,codex --garmi-path ../garmi`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := args[0]
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(g.dir, dir)
			}
			dir, _ = filepath.Abs(dir)
			if ents, err := os.ReadDir(dir); err == nil && len(ents) > 0 {
				return fmt.Errorf("%s already exists and is not empty", dir)
			}
			if garmiPath != "" && !filepath.IsAbs(garmiPath) {
				garmiPath = filepath.Join(g.dir, garmiPath)
			}
			gen, _ := generators.Lookup("workspace")
			ctx := &generators.Context{Root: dir, Now: time.Now}
			plan, err := gen.Run(ctx, generators.Options{Name: filepath.Base(dir), AITargets: splitList(ai), GarmiPath: garmiPath})
			if err != nil {
				return err
			}
			return applyPlan(cmd, dir, plan, dryRun, false)
		},
	}
	cmd.Flags().StringVar(&ai, "ai", "", "comma-separated AI targets: claude,cursor,copilot,codex")
	cmd.Flags().StringVar(&garmiPath, "garmi-path", "", "path to a local Garmi checkout to add to go.work")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the files that would be written")
	return cmd
}
