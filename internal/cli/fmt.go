package cli

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/fessalonline/garmi/internal/cli/command"
	"github.com/fessalonline/garmi/internal/executors"
	"github.com/fessalonline/garmi/internal/workspace"
)

func newFmtCommand(g *globals) *command.Command {
	var project string
	var check bool
	cmd := &command.Command{
		Use:   "fmt",
		Short: "Format Go files and fix their imports with goimports",
		Long: `Fmt runs goimports, a pinned tool (` + executors.ToolGoimports.Describe() + `), on every Go
project of the workspace, or on one with --project. It skips vendor, testdata,
dist, node_modules and directories starting with "." or "_". goimports is run
from PATH, or installed into the user cache on first use. With --check, fmt
lists the files that would change and fails, without writing.`,
		Args: command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			ws, err := g.load()
			if err != nil {
				return err
			}
			var projects []*workspace.Project
			if project != "" {
				p, err := ws.MustProject(project)
				if err != nil {
					return err
				}
				projects = append(projects, p)
			} else {
				projects = ws.Projects
			}
			var files []string
			for _, p := range projects {
				if p.GoModule == "" {
					continue
				}
				fs, err := executors.GoFiles(p.Dir)
				if err != nil {
					return err
				}
				files = append(files, fs...)
			}
			if len(files) == 0 {
				fmt.Fprintln(out(cmd), "fmt: no Go files")
				return nil
			}
			ctx := context.Background()
			tool, err := executors.GoimportsCommand(ctx, cmd.ErrOrStderr(), true)
			if err != nil {
				return err
			}
			listed, err := executors.RunGoimports(ctx, tool, files, check)
			if err != nil {
				return err
			}
			for _, f := range listed {
				if rel, err := filepath.Rel(ws.Root, f); err == nil {
					f = filepath.ToSlash(rel)
				}
				fmt.Fprintln(out(cmd), f)
			}
			if check && len(listed) > 0 {
				return failf("fmt: %d file(s) need formatting; run `garmi fmt`", len(listed))
			}
			if !check {
				fmt.Fprintf(out(cmd), "fmt: %d Go file(s) checked\n", len(files))
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&project, "project", "p", "", "format only this project")
	cmd.Flags().BoolVar(&check, "check", false, "list files that need formatting and fail, without writing")
	return cmd
}
