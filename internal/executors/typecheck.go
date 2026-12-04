package executors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/workspace"
	"github.com/fessalonline/garmi/pkg/gox"
)

// Typecheck checks a project in one cacheable task: Go (`go vet ./...`),
// every .gox file (parse, frontmatter, Scriggo syntax), and, with the native
// TypeScript 7.1 compiler (pkg/tsmap), the TypeScript of `script: ts` pages
// and standalone .ts files.
//
// The first run builds the pinned compiler. When it cannot be found or built
// the TypeScript part is skipped with the ErrTscNotAvailable guidance
// (option requireTS: true makes it an error). `garmi run --no-typecheck` or
// option ts: false skips it.
type Typecheck struct{}

// Name implements scheduler.Executor.
func (Typecheck) Name() string { return "typecheck" }

// Prepare implements scheduler.Executor.
func (Typecheck) Prepare(ctx context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	inv := scheduler.Invocation{Command: "garmi:typecheck", Dir: t.Project.Rel}
	if t.Project.GoModule != "" {
		id, err := goToolchainID(ctx)
		if err != nil {
			return inv, err
		}
		inv.Args = append(inv.Args, "go vet ./...")
		inv.Extra = append(inv.Extra, id)
	}
	if noTypecheck(t) {
		inv.Args = append(inv.Args, "--no-typecheck")
	} else {
		inv.Extra = append(inv.Extra, tsIdentity(ctx))
	}
	return inv, nil
}

// Execute implements scheduler.Executor.
func (Typecheck) Execute(ctx context.Context, t *scheduler.Task, inv scheduler.Invocation, out io.Writer) error {
	dir := t.Project.Dir
	if t.Project.GoModule != "" {
		if err := runCmd(ctx, dir, out, "go", "vet", "./..."); err != nil {
			return err
		}
		fmt.Fprintln(out, "go vet: ok")
	}

	goxFiles, err := workspace.Glob(dir, []string{"**/*.gox", "!dist/**"})
	if err != nil {
		return err
	}
	docs := map[string]*gox.Document{}
	var parseErrs []error
	for _, f := range goxFiles {
		src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return err
		}
		d, err := gox.Parse(f, src)
		if err != nil {
			parseErrs = append(parseErrs, err)
			continue
		}
		docs[f] = d
	}
	layouts := map[string]*gox.Document{}
	for f, d := range docs {
		if rel, ok := cutDir(f, t.Option("layouts", "layouts")); ok {
			layouts[rel] = d
		}
	}
	layoutsDir := t.Option("layouts", "layouts")
	templates, err := tsTemplates(dir, layoutsDir)
	if err != nil {
		return err
	}
	tsLayouts := map[string]bool{}
	for _, f := range templates {
		tsLayouts[gox.TSTemplateName(strings.TrimPrefix(f, layoutsDir+"/"))] = true
	}
	hasLayout := func(name string) bool { _, ok := layouts[name]; return ok || tsLayouts[name] }
	for f, d := range docs {
		for _, sub := range []string{t.Option("pages", "pages"), t.Option("views", "views")} {
			if rel, ok := cutDir(f, sub); ok {
				d.ApplyDefaultLayout(rel+".gox", hasLayout)
			}
		}
	}
	engine := gox.NewScriggo(gox.ScriggoOptions{Layouts: layouts})
	for _, f := range sortedKeys(docs) {
		d := docs[f]
		if d.Frontmatter.Engine == gox.EngineScriggo && d.Frontmatter.Script == gox.ScriptGo {
			if tsLayouts[d.Frontmatter.Layout] {
				// A .ts layout wraps the page at runtime; check the page alone.
				c := *d
				c.Frontmatter.Layout = ""
				d = &c
			}
			if err := engine.Check(d); err != nil {
				parseErrs = append(parseErrs, err)
			}
		}
	}
	if err := errors.Join(parseErrs...); err != nil {
		return fmt.Errorf(".gox: %w", err)
	}
	fmt.Fprintf(out, ".gox: %d file(s) ok\n", len(goxFiles))

	src, err := collectTS(dir, docs, t.Option("pages", "pages"), t.Option("layouts", "layouts"), t.Option("views", "views"))
	if err != nil {
		return err
	}
	return checkTS(ctx, t, src, out)
}

// cutDir strips "dir/" and ".gox" from f when f is inside dir.
func cutDir(f, dir string) (string, bool) {
	prefix := dir + "/"
	if len(f) > len(prefix) && f[:len(prefix)] == prefix {
		rel := f[len(prefix):]
		return rel[:len(rel)-len(".gox")], true
	}
	return "", false
}
