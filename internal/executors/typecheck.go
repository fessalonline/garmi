package executors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mfessal/garmi/internal/scheduler"
	"github.com/mfessal/garmi/internal/workspace"
	"github.com/mfessal/garmi/pkg/gox"
)

// TSFlagEnv enables the experimental TypeScript path of the typecheck
// executor (Phase 3: TS 7.1 content mapper via tsgo).
const TSFlagEnv = "GARMI_EXPERIMENTAL_TS"

// ErrTSTypecheckNotAvailable is returned when TypeScript checking is
// requested before the content mapper exists.
var ErrTSTypecheckNotAvailable = errors.New("TypeScript type checking needs the TS 7.1 content mapper (pkg/tsmap), which arrives in Phase 3; unset " + TSFlagEnv + " to skip TypeScript")

// Typecheck checks Go (`go vet ./...`), every .gox file (parse, frontmatter,
// Scriggo syntax), and — behind GARMI_EXPERIMENTAL_TS until Phase 3 — the
// TypeScript blocks of `script: ts` pages and standalone .ts files.
//
// Options: ts (bool, same as the environment flag).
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
	if tsEnabled(t) {
		inv.Args = append(inv.Args, "ts")
	}
	return inv, nil
}

func tsEnabled(t *scheduler.Task) bool {
	return t.BoolOption("ts", false) || os.Getenv(TSFlagEnv) == "1"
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

	goxFiles, err := workspace.Glob(dir, []string{"**/*.gox"})
	if err != nil {
		return err
	}
	docs := map[string]*gox.Document{}
	var parseErrs []error
	tsBlocks, tsPages := 0, 0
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
		if n := len(d.ScriptBlocks()); n > 0 {
			tsBlocks += n
			tsPages++
		}
	}
	layouts := map[string]*gox.Document{}
	for f, d := range docs {
		if rel, ok := cutDir(f, t.Option("layouts", "layouts")); ok {
			layouts[rel] = d
		}
	}
	engine := gox.NewScriggo(gox.ScriggoOptions{Layouts: layouts})
	for _, f := range sortedKeys(docs) {
		d := docs[f]
		if d.Frontmatter.Engine == gox.EngineScriggo && d.Frontmatter.Script == gox.ScriptGo {
			if err := engine.Check(d); err != nil {
				parseErrs = append(parseErrs, err)
			}
		}
	}
	if err := errors.Join(parseErrs...); err != nil {
		return fmt.Errorf(".gox: %w", err)
	}
	fmt.Fprintf(out, ".gox: %d file(s) ok\n", len(goxFiles))

	tsFiles, err := workspace.Glob(dir, []string{"**/*.ts", "!**/*.d.ts"})
	if err != nil {
		return err
	}
	if tsBlocks == 0 && len(tsFiles) == 0 {
		return nil
	}
	if !tsEnabled(t) {
		fmt.Fprintf(out, "typescript: skipped %d <script lang=\"ts\"> block(s) in %d page(s) and %d .ts file(s); TypeScript checking arrives in Phase 3 (set %s=1 to opt in once available)\n",
			tsBlocks, tsPages, len(tsFiles), TSFlagEnv)
		return nil
	}
	return ErrTSTypecheckNotAvailable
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
