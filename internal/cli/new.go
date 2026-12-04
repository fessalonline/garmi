package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	aipkg "github.com/fessalonline/garmi/internal/ai"
	"github.com/fessalonline/garmi/internal/cli/command"
	"github.com/fessalonline/garmi/internal/generators"
)

func newNewCommand(g *globals) *command.Command {
	var ai, garmiPath string
	var dryRun bool
	cmd := &command.Command{
		Use:   "new <directory>",
		Short: "Create a new Garmi workspace",
		Example: `  garmi new my-workspace
  garmi new my-workspace --ai=claude,cursor,copilot,codex --garmi-path ../garmi`,
		Args: command.ExactArgs(1),
		RunE: func(cmd *command.Command, args []string) error {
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
			if err := applyPlan(cmd, dir, plan, dryRun, false); err != nil || dryRun || ai == "" {
				return err
			}
			// Full AI provisioning: skills, agents, rules, MCP config and the
			// managed AGENTS.md block, from the garmi-ai.yaml just written.
			m, err := aipkg.LoadManifest(dir)
			if err != nil {
				return err
			}
			r, err := aipkg.Sync(dir, m, false)
			if err != nil {
				return err
			}
			printReport(cmd, r, "ai sync", true)
			return nil
		},
	}
	cmd.Flags().StringVar(&ai, "ai", "", "comma-separated AI targets: claude,cursor,copilot,codex")
	cmd.Flags().StringVar(&garmiPath, "garmi-path", "", "path to a local Garmi checkout to add to go.work")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the files that would be written")
	return cmd
}
