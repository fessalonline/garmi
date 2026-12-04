package cli

import (
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"

	"github.com/fessalonline/garmi/internal/ai"
	"github.com/fessalonline/garmi/internal/ai/adapters"
	"github.com/fessalonline/garmi/internal/ai/mcp"
	"github.com/fessalonline/garmi/internal/ai/packs"
	"github.com/fessalonline/garmi/internal/cli/command"
	"github.com/fessalonline/garmi/internal/workspace"
)

func newAICommand(g *globals) *command.Command {
	cmd := &command.Command{
		Use:   "ai",
		Short: "Provision AI coding tools (Claude Code, Cursor, Copilot, Codex) and serve MCP",
		Long: `garmi-ai.yaml is the canonical manifest. ` + "`garmi ai sync`" + ` renders its packs, agents,
rules and MCP configuration into each target's native files and records them in
garmi-ai.lock; generated files must not be edited by hand.`,
	}
	cmd.AddCommand(newAIInit(g), newAISync(g), newAIAddRemove(g, true), newAIAddRemove(g, false),
		newAIStatus(g), newAIDoctor(g), newAIMCP(g))
	return cmd
}

func (g *globals) root() (string, error) { return workspace.Find(g.dir) }

func printReport(cmd *command.Command, r *ai.Report, verb string, applied bool) {
	w := out(cmd)
	for _, c := range r.Changes {
		if c.State == ai.StateOK {
			continue
		}
		label := strings.ToUpper(string(c.State))
		if applied {
			switch {
			case c.State == ai.StateStale:
				label = "REMOVE"
			case c.State == ai.StateMissing && c.Kind == adapters.File.String():
				label = "CREATE"
			default:
				label = "UPDATE"
			}
		}
		fmt.Fprintf(w, "%-9s %-8s %s\n", label, c.Target, c.Path)
	}
	for _, k := range r.Kept {
		fmt.Fprintf(w, "kept %s: no longer generated but edited by hand; delete it yourself\n", k)
	}
	fmt.Fprintf(w, "%s: %d managed fragment(s), %d changed\n", verb, len(r.Changes), len(r.Drift()))
}

// provision writes the manifest (if given) and syncs.
func provision(cmd *command.Command, root string, m *ai.Manifest, force bool) error {
	if err := m.Validate(); err != nil {
		return err
	}
	if err := m.Save(root); err != nil {
		return err
	}
	r, err := ai.Sync(root, m, force)
	if err != nil {
		return err
	}
	printReport(cmd, r, "ai sync", true)
	return nil
}

func newAIInit(g *globals) *command.Command {
	var targets, packList string
	var force bool
	cmd := &command.Command{
		Use:   "init",
		Short: "Create or update garmi-ai.yaml and write every target's files",
		Example: `  garmi ai init --targets=claude,cursor,copilot,codex
  garmi ai init --targets=claude --packs=garmi-core,garmi-ts-templates`,
		Args: command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			root, err := g.root()
			if err != nil {
				return err
			}
			m, err := ai.LoadManifest(root)
			if err != nil {
				m = ai.DefaultManifest(nil)
			}
			if targets != "" {
				m.Targets = splitList(targets)
			}
			if len(m.Targets) == 0 {
				m.Targets = slices.Clone(ai.Targets)
			}
			if packList != "" {
				m.Packs = splitList(packList)
			}
			return provision(cmd, root, m, force)
		},
	}
	cmd.Flags().StringVar(&targets, "targets", "", "comma-separated targets: claude,cursor,copilot,codex (default: the manifest's, or all)")
	cmd.Flags().StringVar(&packList, "packs", "", "comma-separated packs (default: the manifest's)")
	cmd.Flags().BoolVar(&force, "force", false, "overwrite existing files that garmi did not write")
	return cmd
}

func newAISync(g *globals) *command.Command {
	var check, force bool
	cmd := &command.Command{
		Use:   "sync",
		Short: "Render garmi-ai.yaml into each target's files (--check: fail on drift, for CI)",
		Args:  command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			root, err := g.root()
			if err != nil {
				return err
			}
			m, err := ai.LoadManifest(root)
			if err != nil {
				return err
			}
			if !check {
				r, err := ai.Sync(root, m, force)
				if err != nil {
					return err
				}
				printReport(cmd, r, "ai sync", true)
				return nil
			}
			r, err := ai.Check(root, m)
			if err != nil {
				return err
			}
			if d := r.Drift(); len(d) > 0 {
				printReport(cmd, r, "ai sync --check", false)
				return failf("%d AI file(s) differ from garmi-ai.yaml; run `garmi ai sync` (generated files must not be edited by hand)", len(d))
			}
			fmt.Fprintf(out(cmd), "ai sync --check: %d managed fragment(s) in sync\n", len(r.Changes))
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "report drift and exit non-zero instead of writing")
	cmd.Flags().BoolVar(&force, "force", false, "overwrite existing files that garmi did not write")
	return cmd
}

func newAIAddRemove(g *globals, add bool) *command.Command {
	use, short := "add <pack>...", "Add skill packs to garmi-ai.yaml and sync"
	if !add {
		use, short = "remove <pack>...", "Remove skill packs from garmi-ai.yaml and sync"
	}
	return &command.Command{
		Use:   use,
		Short: short,
		Long:  short + ". Packs: " + strings.Join(packs.Names(), ", ") + ".",
		Args:  command.MinimumNArgs(1),
		RunE: func(cmd *command.Command, args []string) error {
			root, err := g.root()
			if err != nil {
				return err
			}
			m, err := ai.LoadManifest(root)
			if err != nil {
				return err
			}
			for _, p := range args {
				has := slices.Contains(m.Packs, p)
				switch {
				case add && !has:
					m.Packs = append(m.Packs, p)
				case !add && has:
					m.Packs = slices.DeleteFunc(m.Packs, func(x string) bool { return x == p })
				case !add:
					return fmt.Errorf("pack %q is not in garmi-ai.yaml (packs: %s)", p, strings.Join(m.Packs, ", "))
				}
			}
			return provision(cmd, root, m, false)
		},
	}
}

func newAIStatus(g *globals) *command.Command {
	return &command.Command{
		Use:   "status",
		Short: "Show targets, packs, agents, MCP transport and drift",
		Args:  command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			root, err := g.root()
			if err != nil {
				return err
			}
			st, err := ai.GetStatus(root)
			if err != nil {
				return err
			}
			w, m := out(cmd), st.Manifest
			fmt.Fprintf(w, "targets: %s\n", strings.Join(m.Targets, ", "))
			for _, t := range m.Targets {
				fmt.Fprintf(w, "  %-8s %d managed fragment(s)\n", t, st.Files[t])
			}
			fmt.Fprintf(w, "packs:   %s\n", strings.Join(m.Packs, ", "))
			fmt.Fprintf(w, "agents:  %s\n", strings.Join(m.Agents, ", "))
			mcpLine := m.MCP.Transport
			if m.MCP.Disabled {
				mcpLine = "disabled"
			} else if m.MCP.Transport == "http" {
				mcpLine += " (" + m.MCP.HTTP.Addr + ")"
			}
			fmt.Fprintf(w, "mcp:     %s\n", mcpLine)
			if d := st.Report.Drift(); len(d) > 0 {
				fmt.Fprintf(w, "drift:   %d fragment(s) differ; run `garmi ai sync`\n", len(d))
				for _, c := range d {
					fmt.Fprintf(w, "  %-9s %s\n", c.State, c.Path)
				}
			} else {
				fmt.Fprintln(w, "drift:   none")
			}
			return nil
		},
	}
}

func newAIDoctor(g *globals) *command.Command {
	return &command.Command{
		Use:   "doctor",
		Short: "Validate the manifest, skill and agent frontmatter, MCP configuration and drift",
		Args:  command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			root, err := g.root()
			if err != nil {
				return err
			}
			errs, warns := 0, 0
			for _, f := range ai.Doctor(root) {
				fmt.Fprintln(out(cmd), f.String())
				switch f.Severity {
				case ai.SevError:
					errs++
				case ai.SevWarning:
					warns++
				}
			}
			if errs > 0 {
				return failf("ai doctor: %d error(s), %d warning(s)", errs, warns)
			}
			fmt.Fprintf(out(cmd), "ai doctor: no errors, %d warning(s)\n", warns)
			return nil
		},
	}
}

func newAIMCP(g *globals) *command.Command {
	var httpAddr string
	cmd := &command.Command{
		Use:   "mcp",
		Short: "Run the Garmi MCP server (stdio by default; --http to listen)",
		Long: `Serves workspace_graph, affected_projects, task_runner (declared tasks only),
cache_status, generator_invoke, typecheck_gox and resolve_types. The transport is
garmi-ai.yaml's mcp.transport unless --http is given.`,
		Args: command.NoArgs,
		RunE: func(cmd *command.Command, _ []string) error {
			root, err := g.root()
			if err != nil {
				return err
			}
			if httpAddr == "" {
				if m, err := ai.LoadManifest(root); err == nil && m.MCP.Transport == "http" {
					httpAddr = m.MCP.HTTP.Addr
				}
			}
			mcp.Version = version
			srv := mcp.New(root)
			srv.Log = cmd.ErrOrStderr()
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			if httpAddr == "" {
				return srv.ServeStdio(ctx)
			}
			ready := make(chan string, 1)
			go func() {
				if addr, ok := <-ready; ok {
					fmt.Fprintf(cmd.ErrOrStderr(), "garmi MCP server listening on http://%s/mcp\n", addr)
				}
			}()
			return srv.ServeHTTP(ctx, httpAddr, ready)
		},
	}
	cmd.Flags().StringVar(&httpAddr, "http", "", "listen on this address (e.g. 127.0.0.1:7777) instead of stdio")
	return cmd
}
