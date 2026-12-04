package executors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/workspace"
	"github.com/fessalonline/garmi/pkg/gox"
	"github.com/fessalonline/garmi/pkg/mvc"
	"github.com/fessalonline/garmi/pkg/tsmap"
)

// SSRBuild compiles a project's .gox pages:
//   - every page and layout is parsed and its frontmatter validated;
//   - Scriggo pages are checked with Scriggo's parser (type checking happens
//     when the server compiles them with its globals at startup);
//   - quicktemplate/templ pages are transpiled into codegenDir and compiled
//     with qtc / templ generate;
//   - dist/ssr/manifest.json lists every page with its file-system route.
//
// Options: pages (default "pages"), layouts (default "layouts"),
// codegenDir (default "views"), package (templ package, default "views").
type SSRBuild struct{}

// Name implements scheduler.Executor.
func (SSRBuild) Name() string { return "ssr-build" }

// Prepare implements scheduler.Executor.
func (SSRBuild) Prepare(ctx context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	args := []string{
		"pages=" + t.Option("pages", "pages"),
		"layouts=" + t.Option("layouts", "layouts"),
		"codegenDir=" + t.Option("codegenDir", "views"),
		"package=" + t.Option("package", "views"),
	}
	return scheduler.Invocation{Command: "garmi:ssr-build", Args: args, Dir: t.Project.Rel,
		Extra: []string{ToolQtc.Describe(), ToolTempl.Describe(), tsIdentity(ctx)}}, nil
}

// PageEntry is one page in the SSR manifest.
type PageEntry struct {
	File      string         `json:"file"`
	Route     string         `json:"route"`
	Engine    gox.EngineName `json:"engine"`
	Script    gox.Script     `json:"script"`
	SSR       bool           `json:"ssr"`
	Layout    string         `json:"layout,omitempty"`
	WASM      string         `json:"wasm,omitempty"`
	Platforms []gox.Platform `json:"platforms"`
	Generated string         `json:"generated,omitempty"`
	// Compiled is the JavaScript of a `script: ts` page (dist/ssr/ts/...).
	Compiled string `json:"compiled,omitempty"`
}

// Manifest is dist/ssr/manifest.json.
type Manifest struct {
	Pages   []PageEntry `json:"pages"`
	Layouts []string    `json:"layouts"`
}

// Execute implements scheduler.Executor.
func (SSRBuild) Execute(ctx context.Context, t *scheduler.Task, _ scheduler.Invocation, out io.Writer) error {
	dir := t.Project.Dir
	pagesDir := t.Option("pages", "pages")
	layoutsDir := t.Option("layouts", "layouts")
	codegenDir := t.Option("codegenDir", "views")

	layouts, err := loadDocs(dir, layoutsDir)
	if err != nil {
		return err
	}
	layoutByName := map[string]*gox.Document{}
	man := Manifest{Pages: []PageEntry{}, Layouts: []string{}}
	for rel, d := range layouts {
		name := strings.TrimSuffix(rel, ".gox")
		layoutByName[name] = d
		man.Layouts = append(man.Layouts, name)
	}
	sort.Strings(man.Layouts)

	pages, err := loadDocs(dir, pagesDir)
	if err != nil {
		return err
	}
	hasLayout := func(name string) bool { _, ok := layoutByName[name]; return ok }
	for rel, d := range pages {
		d.ApplyDefaultLayout(rel, hasLayout)
	}
	if len(pages) == 0 {
		return fmt.Errorf("ssr-build: no .gox pages under %s/%s", t.Project.Rel, pagesDir)
	}
	engine := gox.NewScriggo(gox.ScriggoOptions{Layouts: layoutByName})
	var codegen []*gox.CodegenTemplate
	var errs []string
	rels := sortedKeys(pages)
	routes := map[string]string{}
	tsPages := map[string]*gox.Document{}
	for _, rel := range rels {
		d := pages[rel]
		fm := d.Frontmatter
		entry := PageEntry{File: path.Join(pagesDir, rel), Route: RouteFor(rel), Engine: fm.Engine, Script: fm.Script,
			SSR: fm.SSR, Layout: fm.Layout, WASM: fm.WASM, Platforms: fm.Platforms}
		if prev, dup := routes[entry.Route]; dup {
			errs = append(errs, fmt.Sprintf("%s: route %s is also served by %s", entry.File, entry.Route, prev))
		}
		routes[entry.Route] = entry.File
		switch fm.Engine {
		case gox.EngineScriggo:
			if fm.Script == gox.ScriptTS {
				tsPages[rel] = d
				break
			}
			if err := engine.Check(d); err != nil {
				errs = append(errs, err.Error())
			}
		case gox.EngineQuicktemplate, gox.EngineTempl:
			var e gox.Engine = gox.NewQuicktemplate()
			if fm.Engine == gox.EngineTempl {
				e = gox.NewTempl(t.Option("package", "views"))
			}
			tmpl, err := e.Compile(d)
			if err != nil {
				errs = append(errs, err.Error())
				break
			}
			ct := tmpl.(*gox.CodegenTemplate)
			entry.Generated = path.Join(codegenDir, ct.FileName)
			codegen = append(codegen, ct)
		}
		man.Pages = append(man.Pages, entry)
	}
	if len(errs) > 0 {
		return fmt.Errorf("ssr-build: %d page error(s):\n  %s", len(errs), strings.Join(errs, "\n  "))
	}

	if len(codegen) > 0 {
		if err := writeCodegen(ctx, dir, codegenDir, codegen, out); err != nil {
			return err
		}
	}
	compiled, err := compileTSPages(ctx, t, pagesDir, tsPages, out)
	if err != nil {
		return err
	}
	for i := range man.Pages {
		man.Pages[i].Compiled = compiled[strings.TrimPrefix(man.Pages[i].File, pagesDir+"/")]
	}
	data, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return err
	}
	outDir := filepath.Join(dir, "dist", "ssr")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "manifest.json"), append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "checked %d page(s) and %d layout(s); wrote dist/ssr/manifest.json\n", len(man.Pages), len(man.Layouts))
	return nil
}

func writeCodegen(ctx context.Context, dir, codegenDir string, files []*gox.CodegenTemplate, out io.Writer) error {
	target := filepath.Join(dir, filepath.FromSlash(codegenDir))
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	var qt, tp bool
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(target, f.FileName), f.Source, 0o644); err != nil {
			return err
		}
		qt = qt || f.Engine == gox.EngineQuicktemplate
		tp = tp || f.Engine == gox.EngineTempl
	}
	if qt {
		argv, err := ToolQtc.Command()
		if err != nil {
			return err
		}
		if err := runCmd(ctx, dir, out, append(argv, "-dir="+codegenDir)...); err != nil {
			return fmt.Errorf("qtc: %w", err)
		}
	}
	if tp {
		argv, err := ToolTempl.Command()
		if err != nil {
			return err
		}
		if err := runCmd(ctx, dir, out, append(argv, "generate", "-path", codegenDir)...); err != nil {
			return fmt.Errorf("templ generate: %w", err)
		}
	}
	return nil
}

// loadDocs parses every .gox under root/sub, keyed by path relative to sub.
func loadDocs(root, sub string) (map[string]*gox.Document, error) {
	base := filepath.Join(root, filepath.FromSlash(sub))
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return map[string]*gox.Document{}, nil
	}
	files, err := workspace.Glob(base, []string{"**/*.gox"})
	if err != nil {
		return nil, err
	}
	docs := map[string]*gox.Document{}
	var errs []string
	for _, f := range files {
		src, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		d, err := gox.Parse(path.Join(sub, f), src)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		docs[f] = d
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("%d .gox file(s) failed to parse:\n  %s", len(errs), strings.Join(errs, "\n  "))
	}
	return docs, nil
}

// RouteFor is mvc.RouteFor; kept here so the manifest and the server agree.
func RouteFor(rel string) string { return mvc.RouteFor(rel) }

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// compileTSPages compiles `script: ts` pages with the native TypeScript 7.1
// compiler into dist/ssr/ts/<page>.js, each prefixed with
// gox.CompiledJSHeader, and returns the compiled file of each page (keyed by
// pagesDir-relative path).
func compileTSPages(ctx context.Context, t *scheduler.Task, pagesDir string, pages map[string]*gox.Document, out io.Writer) (map[string]string, error) {
	compiled := map[string]string{}
	dir := t.Project.Dir
	outDir := filepath.Join(dir, filepath.FromSlash(tsmap.OutDir))
	if len(pages) == 0 {
		return compiled, os.RemoveAll(outDir)
	}
	tsc, err := tscCommand(ctx, out, true)
	if errors.Is(err, ErrTscNotAvailable) {
		// Previously compiled JavaScript is kept: the runtime only uses a file
		// whose header matches the current .gox source, so unchanged pages
		// keep working and changed ones report that they need compiling.
		fmt.Fprintf(out, "typescript: %d `script: ts` page(s) not compiled (pages changed since the last compile return an error until compiled): %v\n", len(pages), err)
		return compiled, nil
	}
	if err != nil {
		return nil, err
	}
	if err := os.RemoveAll(outDir); err != nil {
		return nil, err
	}
	proj, err := (&tsSources{pages: pages}).project(dir, pagesDir)
	if err != nil {
		return nil, err
	}
	diags, err := proj.Compile(ctx, tsc, true)
	if err != nil {
		return nil, err
	}
	if n := tsmap.Errors(diags); n > 0 {
		var lines []string
		for _, d := range diags {
			lines = append(lines, d.String())
		}
		return nil, fmt.Errorf("typescript: %d error(s):\n  %s", n, strings.Join(lines, "\n  "))
	}
	for i, rel := range sortedKeys(pages) {
		p := proj.Pages[i]
		js, err := os.ReadFile(proj.Emitted(p.Path))
		if err != nil {
			return nil, fmt.Errorf("typescript: %s was not compiled: %w", p.Display, err)
		}
		target := filepath.Join(outDir, filepath.FromSlash(rel)+".js")
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, append([]byte(gox.CompiledJSHeader(p.Module.Doc)), js...), 0o644); err != nil {
			return nil, err
		}
		compiled[rel] = tsmap.OutDir + "/" + rel + ".js"
	}
	// The emitted copies of the generated modules are no longer needed.
	if err := os.RemoveAll(filepath.Join(outDir, "dist")); err != nil {
		return nil, err
	}
	fmt.Fprintf(out, "typescript %s: compiled %d `script: ts` page(s) to %s\n", TscVersionLabel, len(pages), tsmap.OutDir)
	return compiled, nil
}
