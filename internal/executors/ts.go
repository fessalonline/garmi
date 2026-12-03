package executors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/workspace"
	"github.com/fessalonline/garmi/pkg/gox"
	"github.com/fessalonline/garmi/pkg/tsmap"
)

// NoTypecheckEnv disables TypeScript checking (`garmi run --no-typecheck`).
const NoTypecheckEnv = "GARMI_NO_TYPECHECK"

func noTypecheck(t *scheduler.Task) bool {
	return os.Getenv(NoTypecheckEnv) == "1" || !t.BoolOption("ts", true)
}

// tsToolchain locates TypeScript 7.1 for a task's project.
func tsToolchain(t *scheduler.Task) (*tsmap.Toolchain, error) {
	return tsmap.Locate(t.Project.Dir, t.WorkspaceRoot)
}

// tsIdentity is the cache-key component for the TypeScript toolchain.
func tsIdentity(t *scheduler.Task) string {
	if tc, err := tsToolchain(t); err == nil {
		return "typescript@" + tc.Version
	}
	return "typescript:absent"
}

// tsPages are the `script: ts` pages of a project, keyed by project-relative
// path, plus its standalone .ts files.
type tsSources struct {
	pages   map[string]*gox.Document
	tsFiles []string // project-relative
	blocks  int
}

func collectTS(dir string, docs map[string]*gox.Document) (*tsSources, error) {
	s := &tsSources{pages: map[string]*gox.Document{}}
	for rel, d := range docs {
		if d.Frontmatter.Script == gox.ScriptTS {
			s.pages[rel] = d
			s.blocks += len(d.ScriptBlocks())
		}
	}
	files, err := workspace.Glob(dir, []string{"**/*.ts", "!**/*.d.ts", "!dist/**"})
	if err != nil {
		return nil, err
	}
	s.tsFiles = files
	return s, nil
}

func (s *tsSources) empty() bool { return len(s.pages) == 0 && len(s.tsFiles) == 0 }

func (s *tsSources) describe() string {
	return fmt.Sprintf("%d `script: ts` page(s) with %d <script lang=\"ts\"> block(s) and %d .ts file(s)", len(s.pages), s.blocks, len(s.tsFiles))
}

// checkTS type-checks the TypeScript of a project with the TS 7.1 content
// mapper. A missing toolchain is reported and skipped unless required.
func checkTS(ctx context.Context, t *scheduler.Task, src *tsSources, out io.Writer) error {
	if src.empty() {
		return nil
	}
	if noTypecheck(t) {
		fmt.Fprintf(out, "typescript: skipped %s (--no-typecheck)\n", src.describe())
		return nil
	}
	tc, err := tsToolchain(t)
	if errors.Is(err, tsmap.ErrTsgoNotInstalled) && !t.BoolOption("requireTS", false) {
		fmt.Fprintf(out, "typescript: skipped %s: %v\n", src.describe(), err)
		return nil
	}
	if err != nil {
		return err
	}
	sess, err := tsmap.Start(ctx, tc, t.Project.Dir)
	if err != nil {
		return err
	}
	defer sess.Close()
	var pages []*tsmap.Page
	for _, rel := range sortedKeys(src.pages) {
		p, err := tsmap.NewPage(src.pages[rel], filepath.Join(t.Project.Dir, filepath.FromSlash(rel)), rel)
		if err != nil {
			return err
		}
		pages = append(pages, p)
	}
	var abs []string
	for _, f := range src.tsFiles {
		abs = append(abs, filepath.Join(t.Project.Dir, filepath.FromSlash(f)))
	}
	diags, err := (&tsmap.Checker{Session: sess}).Check(pages, abs, func(f string) string {
		if r, err := filepath.Rel(t.Project.Dir, f); err == nil {
			return filepath.ToSlash(r)
		}
		return f
	})
	if err != nil {
		return err
	}
	errs := 0
	for _, d := range diags {
		fmt.Fprintln(out, d.String())
		if d.Severity == "error" {
			errs++
		}
	}
	if errs > 0 {
		return fmt.Errorf("typescript: %d error(s)", errs)
	}
	fmt.Fprintf(out, "typescript %s: %s ok\n", tc.Version, src.describe())
	return nil
}
