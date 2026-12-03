// Package cli implements the garmi command tree.
package cli

import (
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/spf13/cobra"
)

// Build metadata, set with -ldflags "-X github.com/fessalonline/garmi/internal/cli.version=…".
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// NewRootCommand builds the garmi root command and its subcommands.
func NewRootCommand(out, errOut io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:   "garmi",
		Short: "Garmi: a Go-native full-stack framework and monorepo CLI",
		Long: `Garmi builds Go-native full-stack applications from explicit modules,
.gox server-rendered pages and TinyGo WASM islands, and manages them as a
monorepo with a project graph, affected detection and a content-addressed cache.`,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetOut(out)
	root.SetErr(errOut)
	root.SetVersionTemplate("garmi {{.Version}}\n")
	g := &globals{}
	root.PersistentFlags().StringVarP(&g.dir, "cwd", "C", ".", "run as if garmi was started in this directory")
	root.AddCommand(
		newVersionCommand(),
		newNewCommand(g),
		newGenerateCommand(g),
		newRunCommand(g),
		newAffectedCommand(g),
		newGraphCommand(g),
		newLintCommand(g),
		newFmtCommand(g),
		newCacheCommand(g),
		newDoctorCommand(),
		newListCommand(g),
		newAICommand(g),
		newMobileCommand(g),
	)
	return root
}

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version and build information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "garmi %s (commit %s, built %s, %s %s/%s)\n",
				version, commit, date, runtime.Version(), runtime.GOOS, runtime.GOARCH)
			return err
		},
	}
}

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	if err := NewRootCommand(os.Stdout, os.Stderr).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "garmi:", err)
		return 1
	}
	return 0
}
