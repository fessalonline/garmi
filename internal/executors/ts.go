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
	"github.com/fessalonline/garmi/pkg/tsmap"
)

// NoTypecheckEnv disables TypeScript checking (`garmi run --no-typecheck`).
const NoTypecheckEnv = "GARMI_NO_TYPECHECK"

func noTypecheck(t *scheduler.Task) bool {
	return os.Getenv(NoTypecheckEnv) == "1" || !t.BoolOption("ts", true)
}

// tscCommand finds (or, with install, builds) the native TypeScript
// compiler; replaceable in tests.
var tscCommand = TscCommand

// tsIdentity is the cache-key component for the TypeScript compiler.
func tsIdentity(ctx context.Context) string { return TscIdentity(ctx) }

// tsSources are the TypeScript of a project: `script: ts` pages keyed by
// project-relative path, .ts templates (pages, layouts and views), and its
// other .ts files.
type tsSources struct {
	pages     map[string]*gox.Document
	templates []string // project-relative
	other     []string // project-relative
	blocks    int
}

// collectTS finds the TypeScript of the project at dir; templateDirs are
// its pages, layouts and views directories.
func collectTS(dir string, docs map[string]*gox.Document, templateDirs ...string) (*tsSources, error) {
	s := &tsSources{pages: map[string]*gox.Document{}}
	for rel, d := range docs {
		if d.Frontmatter.Script == gox.ScriptTS {
			s.pages[rel] = d
			s.blocks += len(d.ScriptBlocks())
		}
	}
	files, err := workspace.Glob(dir, []string{"**/*.ts", "!**/*.d.ts", "!dist/**", "!node_modules/**"})
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		inTemplates := false
		for _, d := range templateDirs {
			inTemplates = inTemplates || strings.HasPrefix(f, d+"/")
		}
		switch {
		case inTemplates && gox.IsTSTemplate(f):
			s.templates = append(s.templates, f)
		case inTemplates:
			// props.gen.ts: compiled with the templates that import it.
		default:
			s.other = append(s.other, f)
		}
	}
	return s, nil
}

func (s *tsSources) empty() bool {
	return len(s.pages) == 0 && len(s.templates) == 0 && len(s.other) == 0
}

func (s *tsSources) describe() string {
	return fmt.Sprintf("%d `script: ts` page(s) with %d <script lang=\"ts\"> block(s), %d .ts template(s) and %d other .ts file(s)", len(s.pages), s.blocks, len(s.templates), len(s.other))
}

// checkTS type-checks the TypeScript of a project with the native
// TypeScript 7.1 compiler, which it builds on first use. A compiler that
// cannot be built is reported and skipped unless option requireTS is set.
func checkTS(ctx context.Context, t *scheduler.Task, src *tsSources, out io.Writer) error {
	if src.empty() {
		return nil
	}
	if noTypecheck(t) {
		fmt.Fprintf(out, "typescript: skipped %s (--no-typecheck)\n", src.describe())
		return nil
	}
	tsc, err := tscCommand(ctx, out, true)
	if errors.Is(err, ErrTscNotAvailable) && !t.BoolOption("requireTS", false) {
		fmt.Fprintf(out, "typescript: skipped %s: %v\n", src.describe(), err)
		return nil
	}
	if err != nil {
		return err
	}
	proj, err := src.project(t.Project.Dir, "")
	if err != nil {
		return err
	}
	diags, err := proj.Compile(ctx, tsc, false)
	if err != nil {
		return err
	}
	for _, d := range diags {
		fmt.Fprintln(out, d.String())
	}
	if n := tsmap.Errors(diags); n > 0 {
		return fmt.Errorf("typescript: %d error(s)", n)
	}
	fmt.Fprintf(out, "typescript %s: %s ok\n", TscVersionLabel, src.describe())
	return nil
}

// project builds the tsmap project of src. Page keys are relative to
// pagesDir within dir ("" when they are project-relative).
func (s *tsSources) project(dir, pagesDir string) (*tsmap.Project, error) {
	proj := &tsmap.Project{Dir: dir}
	for _, rel := range sortedKeys(s.pages) {
		full := rel
		if pagesDir != "" {
			full = pagesDir + "/" + rel
		}
		p, err := tsmap.NewPage(s.pages[rel], dir, full, full)
		if err != nil {
			return nil, err
		}
		proj.Pages = append(proj.Pages, p)
	}
	for _, f := range s.templates {
		proj.Files = append(proj.Files, filepath.Join(dir, filepath.FromSlash(f)))
	}
	for _, f := range s.other {
		proj.Other = append(proj.Other, filepath.Join(dir, filepath.FromSlash(f)))
	}
	return proj, nil
}
