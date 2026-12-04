package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/fessalonline/garmi/internal/executors"
	"github.com/fessalonline/garmi/internal/generators"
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
			c.Flags().BoolVar(&o.TS, "ts", false, "web apps: write layouts/main.ts and pages/index.ts instead of .gox (ADR 0008)")
		}},
		"module": {"module <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			c.Flags().BoolVar(&o.WithRepository, "with-repository", false, "scaffold a sqlc repository and a UnitOfWork-aware service")
			c.Flags().BoolVar(&o.Explicit, "explicit", false, "write a hand-written module.go instead of letting garmi g wire infer module_gen.go")
		}},
		"controller": {"controller <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			moduleFlag(c, o)
		}},
		"service": {"service <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			moduleFlag(c, o)
		}},
		"middleware": {"middleware <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			moduleFlag(c, o)
			c.Flags().StringVar(&o.Template, "template", "basic", "basic (code before and after the handler), guard (a policy port; 401/403 or a login redirect) or recover (panics become a logged 500)")
		}},
		"adapter": {"adapter <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			moduleFlag(c, o)
			c.Flags().StringVar(&o.Port, "port", "", "the interface the adapter implements; created in domain.go if the module lacks it")
			c.Flags().BoolVar(&o.HTTP, "http", false, "a JSON-over-HTTP adapter; adds <NAME>_BASE_URL and <NAME>_TIMEOUT to the module's Config")
			c.Flags().BoolVar(&o.Replace, "replace", false, "swap out the module's current provider of the port (its file stays)")
		}},
		"config": {"config <module>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			c.Flags().StringArrayVar(&o.Keys, "key", nil, "a setting NAME:type[=default] (repeatable); types string, int, bool, duration, url, secret; no default means required")
		}},
		"page": {"page <path>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			c.Flags().BoolVar(&o.TS, "ts", false, "write pages/<path>.ts, a TypeScript page, instead of .gox (ADR 0008)")
		}},
		"repository": {"repository <module>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			c.Flags().StringVar(&o.Engine, "engine", "sqlc", "persistence engine: sqlc (default), ent or gorm")
		}},
		"migration": {"migration <name>", cobra.ExactArgs(1), projectFlag},
		"resource": {"resource <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			c.Flags().StringVar(&o.Web, "web", "", "api target only: also generate pages in this web app that call the api")
			c.Flags().BoolVar(&o.Explicit, "explicit", false, "write a hand-written module.go instead of letting garmi g wire infer module_gen.go")
			c.Flags().BoolVar(&o.TS, "ts", false, "write the views as .ts templates (index, show, form) instead of .gox (ADR 0008)")
		}},
		"wire": {"wire", cobra.NoArgs, func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			c.Flags().BoolVar(&o.Explain, "explain", false, "print why each entry of an inferred module_gen.go was included")
		}},
		"graphql":        {"graphql <name>", cobra.ExactArgs(1), projectFlag},
		"wasm-component": {"wasm-component <name>", cobra.ExactArgs(1), projectFlag},
		"mobile-app": {"mobile-app <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			c.Flags().StringVar(&o.Web, "web", "", "share the .gox pages, layouts and page data of this web app")
			c.Flags().StringVar(&o.AppID, "app-id", "", "application / bundle ID (default com.example.<name>)")
			c.Flags().StringVar(&o.ModulePath, "module-path", "", "Go module path (default <workspace>/apps/<name>)")
		}},
		"mobile-lib": {"mobile-lib <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			c.Flags().StringVar(&o.ModulePath, "module-path", "", "Go module path (default <workspace>/libs/<name>)")
		}},
		"mobile-native": {"mobile-native <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			c.Flags().StringVar(&o.ModulePath, "module-path", "", "Go module path (default <workspace>/apps/<name>)")
		}},
		"interop-flutter": {"interop-flutter <name>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			c.Flags().StringVar(&o.Bridge, "bridge", "ffi", "bridge kind: ffi (dart:ffi over a C shared library)")
			c.Flags().StringVar(&o.ModulePath, "module-path", "", "Go module path (default <workspace>/libs/<name>)")
		}},
		"migrate": {"migrate <source-dir>", cobra.ExactArgs(1), func(c *cobra.Command, o *generators.Options) {
			projectFlag(c, o)
			c.Flags().StringVar(&o.From, "from", "", "source framework: nestjs (modules), express (route handlers) or nextjs (pages)")
			c.Flags().StringVar(&o.Module, "module", "", "express: Garmi module name (default: the source directory name)")
		}},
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
				if gen.Name == "migrate" {
					// The source is relative to where garmi was started, not to -C.
					abs, err := filepath.Abs(args[0])
					if err != nil {
						return err
					}
					o.Source, o.Name = abs, ""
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
	res, notes, err := generators.ApplyAll(root, plan, dryRun, force, time.Now)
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
	for _, p := range res.Removed {
		fmt.Fprintf(w, "%sREMOVE %s\n", prefix, p)
	}
	for _, p := range res.Unchanged {
		fmt.Fprintf(w, "%sUNCHANGED %s\n", prefix, p)
	}
	for _, n := range notes {
		fmt.Fprintf(w, "note: %s\n", n)
	}
	if !dryRun {
		formatWritten(w, root, res)
	}
	return nil
}

// formatWritten runs goimports on the Go files a generator wrote, when it is
// already on PATH or cached (ADR 0007). Generators write complete imports,
// so a missing goimports is not an error and nothing is installed.
func formatWritten(w io.Writer, root string, res *generators.Result) {
	var files []string
	for _, list := range [][]string{res.Created, res.Updated, res.Overwritten} {
		for _, p := range list {
			abs := filepath.Join(root, filepath.FromSlash(p))
			if strings.HasSuffix(p, ".go") && !executors.Generated(abs) {
				files = append(files, abs)
			}
		}
	}
	if len(files) == 0 {
		return
	}
	ctx := context.Background()
	tool, err := executors.GoimportsCommand(ctx, io.Discard, false)
	if err != nil {
		return
	}
	if _, err := executors.RunGoimports(ctx, tool, files, false); err != nil {
		fmt.Fprintf(w, "note: %v\n", err)
	}
}
