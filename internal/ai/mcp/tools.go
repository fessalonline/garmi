package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/fessalonline/garmi/internal/executors"
	"github.com/fessalonline/garmi/internal/generators"
	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/workspace"
	"github.com/fessalonline/garmi/pkg/gox"
	"github.com/fessalonline/garmi/pkg/tsmap"
)

func (s *Server) register(srv *sdk.Server) {
	sdk.AddTool(srv, &sdk.Tool{Name: "workspace_graph",
		Description: "Project dependency graph of the Garmi workspace: projects (kind, path, declared tasks, dependencies) and edges. format=dot adds Graphviz DOT."},
		s.workspaceGraph)
	sdk.AddTool(srv, &sdk.Tool{Name: "affected_projects",
		Description: "Projects affected by changes since a git base ref (or by an explicit list of changed files), with the reason each was selected."},
		s.affectedProjects)
	sdk.AddTool(srv, &sdk.Tool{Name: "task_runner",
		Description: "Run a task (e.g. build, test, typecheck, ssr) in one project, after the tasks it depends on, using the cache. Only tasks declared in the project's project.yaml can run; anything else is rejected."},
		s.taskRunner)
	sdk.AddTool(srv, &sdk.Tool{Name: "cache_status",
		Description: "Task cache statistics (entries, size, cumulative hit rate) and, per declared task, whether its current inputs are cached (hit) or would run (miss)."},
		s.cacheStatus)
	sdk.AddTool(srv, &sdk.Tool{Name: "generator_invoke",
		Description: "Run a garmi generator: app, module, controller, service, resource, page, repository, migration, wire, graphql, wasm-component. resource creates a wired CRUD feature (MVC pages in a web app, a JSON API in an api app; web adds pages calling the api). Use dryRun first; existing files that differ are never overwritten."},
		s.generatorInvoke)
	sdk.AddTool(srv, &sdk.Tool{Name: "typecheck_gox",
		Description: "Type-check the TypeScript of `script: ts` .gox pages and .ts files with the native TypeScript 7.1 compiler (no Node.js); diagnostics use .gox line/column. Also reports .gox parse errors."},
		s.typecheckGox)
	sdk.AddTool(srv, &sdk.Tool{Name: "resolve_types",
		Description: "TypeScript type at a 1-based line and column of a `script: ts` .gox page (workspace-relative path)."},
		s.resolveTypes)
}

func (s *Server) load() (*workspace.Workspace, *workspace.Graph, error) {
	ws, err := workspace.Load(s.Root)
	if err != nil {
		return nil, nil, err
	}
	g, err := workspace.NewGraph(ws)
	if err != nil {
		return nil, nil, err
	}
	return ws, g, nil
}

// --- workspace_graph -----------------------------------------------------------

type graphIn struct {
	Format string `json:"format,omitempty" jsonschema:"json (default) or dot"`
}

type projectInfo struct {
	Name         string   `json:"name"`
	Kind         string   `json:"kind"`
	Path         string   `json:"path"`
	Tasks        []string `json:"tasks"`
	Dependencies []string `json:"dependencies"`
	Dependents   []string `json:"dependents"`
}

type graphOut struct {
	Projects []projectInfo `json:"projects"`
	Order    []string      `json:"order" jsonschema:"topological order, dependencies first"`
	DOT      string        `json:"dot,omitempty"`
}

func (s *Server) workspaceGraph(_ context.Context, _ *sdk.CallToolRequest, in graphIn) (*sdk.CallToolResult, graphOut, error) {
	ws, g, err := s.load()
	if err != nil {
		return nil, graphOut{}, err
	}
	out := graphOut{Order: g.TopoOrder()}
	for _, p := range ws.Projects {
		out.Projects = append(out.Projects, projectInfo{Name: p.Name, Kind: p.Config.Kind, Path: p.Rel, Tasks: keys(p.Config.Tasks),
			Dependencies: nonNil(g.Deps(p.Name)), Dependents: nonNil(g.Dependents(p.Name))})
	}
	if in.Format == "dot" {
		out.DOT = g.DOT()
	} else if in.Format != "" && in.Format != "json" {
		return nil, graphOut{}, fmt.Errorf("format must be json or dot, got %q", in.Format)
	}
	return nil, out, nil
}

// --- affected_projects ----------------------------------------------------------

type affectedIn struct {
	Base  string   `json:"base,omitempty" jsonschema:"git base ref (default main)"`
	Files []string `json:"files,omitempty" jsonschema:"changed files relative to the workspace root; when set, git is not used"`
}

type affectedItem struct {
	Project string `json:"project"`
	Reason  string `json:"reason"`
}

type affectedOut struct {
	Changed  []string       `json:"changed"`
	Affected []affectedItem `json:"affected"`
}

func (s *Server) affectedProjects(ctx context.Context, _ *sdk.CallToolRequest, in affectedIn) (*sdk.CallToolResult, affectedOut, error) {
	ws, g, err := s.load()
	if err != nil {
		return nil, affectedOut{}, err
	}
	changed := in.Files
	if len(changed) == 0 {
		base := in.Base
		if base == "" {
			base = "main"
		}
		if changed, err = workspace.GitChanges(ctx, nil, ws.Root, base); err != nil {
			return nil, affectedOut{}, err
		}
	}
	out := affectedOut{Changed: nonNil(changed), Affected: []affectedItem{}}
	for _, a := range workspace.ComputeAffected(ws, g, changed) {
		out.Affected = append(out.Affected, affectedItem{Project: a.Project, Reason: a.Reason()})
	}
	return nil, out, nil
}

// --- task_runner ------------------------------------------------------------------

type taskIn struct {
	Project   string `json:"project" jsonschema:"project name"`
	Task      string `json:"task" jsonschema:"a task declared in the project's project.yaml"`
	SkipCache bool   `json:"skipCache,omitempty" jsonschema:"ignore cached results"`
}

type taskResult struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Duration string `json:"duration"`
	Error    string `json:"error,omitempty"`
}

type taskOut struct {
	OK      bool         `json:"ok"`
	Results []taskResult `json:"results"`
	Log     string       `json:"log"`
}

// ErrUndeclaredTask is returned by task_runner for tasks not in project.yaml.
var ErrUndeclaredTask = errors.New("task is not declared in project.yaml")

func cacheDir(ws *workspace.Workspace) string {
	dir := ws.Config.Cache.Dir
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(ws.Root, dir)
	}
	return dir
}

func (s *Server) scheduler(ws *workspace.Workspace, out *bytes.Buffer, skip bool) *scheduler.Scheduler {
	return &scheduler.Scheduler{Executors: executors.Default(), Cache: scheduler.NewLocalCache(cacheDir(ws)),
		Parallel: ws.Config.Parallel.Workers(), SkipCache: skip, Out: out}
}

func (s *Server) taskRunner(ctx context.Context, _ *sdk.CallToolRequest, in taskIn) (*sdk.CallToolResult, taskOut, error) {
	ws, g, err := s.load()
	if err != nil {
		return nil, taskOut{}, err
	}
	p, err := ws.MustProject(in.Project)
	if err != nil {
		return nil, taskOut{}, err
	}
	if _, ok := p.Config.Tasks[in.Task]; !ok || in.Task == "" {
		return nil, taskOut{}, fmt.Errorf("%w: task %q is not declared in %s/project.yaml (declared tasks: %s); task_runner only runs declared tasks",
			ErrUndeclaredTask, in.Task, p.Rel, strings.Join(keys(p.Config.Tasks), ", "))
	}
	plan, err := scheduler.BuildPlan(ws, g, []string{in.Task}, []string{in.Project})
	if err != nil {
		return nil, taskOut{}, err
	}
	var log bytes.Buffer
	sched := s.scheduler(ws, &log, in.SkipCache)
	sum, err := sched.Run(ctx, plan)
	if err != nil {
		return nil, taskOut{}, err
	}
	out := taskOut{OK: !sum.Failed(), Log: log.String()}
	hits := sum.Count(scheduler.StatusCacheHit)
	scheduler.RecordStats(cacheDir(ws), hits, len(sum.Results)-hits)
	for _, r := range sum.Results {
		tr := taskResult{ID: r.ID, Status: string(r.Status), Duration: r.Duration.Round(time.Millisecond).String()}
		if r.Err != nil {
			tr.Error = r.Err.Error()
		}
		out.Results = append(out.Results, tr)
	}
	return nil, out, nil
}

// --- cache_status -------------------------------------------------------------------

type cacheIn struct {
	Project string `json:"project,omitempty" jsonschema:"limit per-task status to this project"`
	Task    string `json:"task,omitempty" jsonschema:"limit per-task status to this task"`
}

type cacheOut struct {
	Dir       string                     `json:"dir"`
	Entries   int                        `json:"entries"`
	DiskBytes int64                      `json:"diskBytes"`
	Runs      int                        `json:"runs"`
	Hits      int                        `json:"hits"`
	Misses    int                        `json:"misses"`
	HitRate   float64                    `json:"hitRatePercent"`
	Tasks     []scheduler.TaskCacheState `json:"tasks"`
}

func (s *Server) cacheStatus(ctx context.Context, _ *sdk.CallToolRequest, in cacheIn) (*sdk.CallToolResult, cacheOut, error) {
	ws, g, err := s.load()
	if err != nil {
		return nil, cacheOut{}, err
	}
	sched := s.scheduler(ws, &bytes.Buffer{}, false)
	local := sched.Cache.(*scheduler.LocalCache)
	dir := local.Dir
	entries, err := local.List(ctx)
	if err != nil {
		return nil, cacheOut{}, err
	}
	st := scheduler.ReadStats(dir)
	out := cacheOut{Dir: dir, Entries: len(entries), DiskBytes: local.DiskUsage(),
		Runs: st.Runs, Hits: st.Hits, Misses: st.Misses, HitRate: st.HitRate(), Tasks: []scheduler.TaskCacheState{}}
	var projects []string
	if in.Project != "" {
		if _, err := ws.MustProject(in.Project); err != nil {
			return nil, cacheOut{}, err
		}
		projects = []string{in.Project}
	}
	tasks := map[string]bool{}
	for _, p := range ws.Projects {
		if in.Project != "" && p.Name != in.Project {
			continue
		}
		for t := range p.Config.Tasks {
			if in.Task == "" || t == in.Task {
				tasks[t] = true
			}
		}
	}
	if len(tasks) == 0 {
		return nil, out, nil
	}
	plan, err := scheduler.BuildPlan(ws, g, keys(tasks), projects)
	if err != nil {
		return nil, cacheOut{}, err
	}
	states, err := sched.CacheStates(ctx, plan)
	if err != nil {
		return nil, cacheOut{}, err
	}
	sort.Slice(states, func(i, j int) bool { return states[i].ID < states[j].ID })
	out.Tasks = states
	return nil, out, nil
}

// --- generator_invoke ------------------------------------------------------------------

type genIn struct {
	Generator      string   `json:"generator" jsonschema:"app, module, controller, service, middleware, config, adapter, resource, page, repository, migration, wire, graphql or wasm-component"`
	Name           string   `json:"name,omitempty" jsonschema:"name argument (module name, page path, ...)"`
	Project        string   `json:"project,omitempty"`
	Module         string   `json:"module,omitempty"`
	Engine         string   `json:"engine,omitempty" jsonschema:"repository engine: sqlc, ent or gorm"`
	Kind           string   `json:"kind,omitempty" jsonschema:"app kind: api, web or lib"`
	WithRepository bool     `json:"withRepository,omitempty"`
	Web            string   `json:"web,omitempty" jsonschema:"resource with an api project: also generate pages in this web app"`
	Template       string   `json:"template,omitempty" jsonschema:"middleware: basic, guard or recover"`
	Keys           []string `json:"keys,omitempty" jsonschema:"config: settings as NAME:type[=default]; types string, int, bool, duration, url, secret"`
	Port           string   `json:"port,omitempty" jsonschema:"adapter: the port interface it implements"`
	HTTP           bool     `json:"http,omitempty" jsonschema:"adapter: JSON over HTTP, configured from the module's Config"`
	Replace        bool     `json:"replace,omitempty" jsonschema:"adapter: replace the module's current provider of the port"`
	Explicit       bool     `json:"explicit,omitempty" jsonschema:"module, resource: write a hand-written module.go instead of an inferred module_gen.go"`
	Explain        bool     `json:"explain,omitempty" jsonschema:"wire: explain every entry of inferred modules in the notes"`
	TS             bool     `json:"ts,omitempty" jsonschema:"app (web), page, resource: write .ts templates instead of .gox"`
	DryRun         bool     `json:"dryRun,omitempty" jsonschema:"report the files without writing them"`
	Force          bool     `json:"force,omitempty" jsonschema:"overwrite existing files that differ"`
}

type genOut struct {
	DryRun      bool     `json:"dryRun"`
	Created     []string `json:"created"`
	Updated     []string `json:"updated"`
	Overwritten []string `json:"overwritten"`
	Unchanged   []string `json:"unchanged"`
	Removed     []string `json:"removed"`
	Notes       []string `json:"notes"`
}

func (s *Server) generatorInvoke(_ context.Context, _ *sdk.CallToolRequest, in genIn) (*sdk.CallToolResult, genOut, error) {
	if in.Generator == "workspace" {
		return nil, genOut{}, errors.New("the workspace generator is `garmi new`; it cannot run inside an existing workspace")
	}
	gen, ok := generators.Lookup(in.Generator)
	if !ok {
		var names []string
		for _, g := range generators.All() {
			if g.Name != "workspace" {
				names = append(names, g.Name)
			}
		}
		return nil, genOut{}, fmt.Errorf("unknown generator %q (available: %s)", in.Generator, strings.Join(names, ", "))
	}
	ws, err := workspace.Load(s.Root)
	if err != nil {
		return nil, genOut{}, err
	}
	plan, err := gen.Run(&generators.Context{Root: ws.Root, Workspace: ws, Now: time.Now}, generators.Options{
		Name: in.Name, Project: in.Project, Module: in.Module, Engine: in.Engine, Kind: in.Kind, WithRepository: in.WithRepository, Web: in.Web,
		Template: in.Template, Keys: in.Keys, Port: in.Port, HTTP: in.HTTP, Replace: in.Replace,
		Explicit: in.Explicit, Explain: in.Explain, TS: in.TS,
	})
	if err != nil {
		return nil, genOut{}, err
	}
	res, notes, err := generators.ApplyAll(ws.Root, plan, in.DryRun, in.Force, time.Now)
	if err != nil {
		return nil, genOut{}, err
	}
	return nil, genOut{DryRun: in.DryRun, Created: nonNil(res.Created), Updated: nonNil(res.Updated), Overwritten: nonNil(res.Overwritten),
		Unchanged: nonNil(res.Unchanged), Removed: nonNil(res.Removed), Notes: nonNil(notes)}, nil
}

// --- typecheck_gox and resolve_types --------------------------------------------------------

type typecheckIn struct {
	Project string `json:"project,omitempty" jsonschema:"project to check (default: every project with .gox files)"`
}

type typecheckOut struct {
	TypeScript  string             `json:"typescript" jsonschema:"TypeScript version used"`
	Pages       int                `json:"pages" jsonschema:"script: ts pages checked"`
	TSFiles     int                `json:"tsFiles"`
	ParseErrors []string           `json:"parseErrors"`
	Diagnostics []tsmap.Diagnostic `json:"diagnostics"`
}

type projectTS struct {
	project *workspace.Project
	ts      *tsmap.Project
	byFile  map[string]*tsmap.Page // workspace-relative .gox path
	parse   []string
}

func collect(p *workspace.Project) (*projectTS, error) {
	out := &projectTS{project: p, ts: &tsmap.Project{Dir: p.Dir}, byFile: map[string]*tsmap.Page{}}
	files, err := workspace.Glob(p.Dir, []string{"**/*.gox", "!dist/**"})
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		src, err := os.ReadFile(filepath.Join(p.Dir, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		rel := p.Rel + "/" + f
		doc, err := gox.Parse(rel, src)
		if err != nil {
			out.parse = append(out.parse, err.Error())
			continue
		}
		if doc.Frontmatter.Script != gox.ScriptTS {
			continue
		}
		page, err := tsmap.NewPage(doc, p.Dir, f, rel)
		if err != nil {
			out.parse = append(out.parse, err.Error())
			continue
		}
		out.ts.Pages = append(out.ts.Pages, page)
		out.byFile[rel] = page
	}
	ts, err := workspace.Glob(p.Dir, []string{"**/*.ts", "!**/*.d.ts", "!dist/**"})
	if err != nil {
		return nil, err
	}
	for _, f := range ts {
		out.ts.Files = append(out.ts.Files, filepath.Join(p.Dir, filepath.FromSlash(f)))
	}
	return out, nil
}

func (pt *projectTS) empty() bool { return len(pt.ts.Pages) == 0 && len(pt.ts.Files) == 0 }

func (s *Server) typecheckGox(ctx context.Context, _ *sdk.CallToolRequest, in typecheckIn) (*sdk.CallToolResult, typecheckOut, error) {
	ws, err := workspace.Load(s.Root)
	if err != nil {
		return nil, typecheckOut{}, err
	}
	projects := ws.Projects
	if in.Project != "" {
		p, err := ws.MustProject(in.Project)
		if err != nil {
			return nil, typecheckOut{}, err
		}
		projects = []*workspace.Project{p}
	}
	out := typecheckOut{ParseErrors: []string{}, Diagnostics: []tsmap.Diagnostic{}}
	var tsc []string
	for _, p := range projects {
		pt, err := collect(p)
		if err != nil {
			return nil, typecheckOut{}, err
		}
		out.ParseErrors = append(out.ParseErrors, pt.parse...)
		if pt.empty() {
			continue
		}
		if tsc == nil {
			if tsc, err = executors.TscCommand(ctx, s.Log, true); err != nil {
				return nil, typecheckOut{}, err
			}
			out.TypeScript = executors.TscVersionLabel
			if v, err := executors.TscVersion(ctx, tsc); err == nil {
				out.TypeScript = v
			}
		}
		diags, err := pt.ts.Compile(ctx, tsc, false)
		if err != nil {
			return nil, typecheckOut{}, err
		}
		for i := range diags {
			if diags[i].File != "" && !strings.HasPrefix(diags[i].File, p.Rel+"/") {
				diags[i].File = p.Rel + "/" + diags[i].File
			}
		}
		out.Pages += len(pt.ts.Pages)
		out.TSFiles += len(pt.ts.Files)
		out.Diagnostics = append(out.Diagnostics, diags...)
	}
	return nil, out, nil
}

type resolveIn struct {
	File   string `json:"file" jsonschema:"workspace-relative path of a script: ts .gox page or a .ts file, e.g. apps/web/pages/stats.gox"`
	Line   int    `json:"line" jsonschema:"1-based line"`
	Column int    `json:"column" jsonschema:"1-based column (bytes)"`
}

type resolveOut struct {
	Type string `json:"type"`
}

// resolveTypes answers with the hover text of the native compiler's
// language server (`tsc --lsp --stdio`, ADR 0008). A .gox position is
// mapped into the page's generated module first.
func (s *Server) resolveTypes(ctx context.Context, _ *sdk.CallToolRequest, in resolveIn) (*sdk.CallToolResult, resolveOut, error) {
	ws, err := workspace.Load(s.Root)
	if err != nil {
		return nil, resolveOut{}, err
	}
	file := filepath.ToSlash(filepath.Clean(in.File))
	var proj *workspace.Project
	for _, p := range ws.Projects {
		if strings.HasPrefix(file, p.Rel+"/") {
			proj = p
		}
	}
	if proj == nil {
		return nil, resolveOut{}, fmt.Errorf("%s is not in a project of this workspace", in.File)
	}
	pt, err := collect(proj)
	if err != nil {
		return nil, resolveOut{}, err
	}
	var path, src string
	var off int
	switch {
	case strings.HasSuffix(file, ".gox"):
		page := pt.byFile[file]
		if page == nil {
			return nil, resolveOut{}, fmt.Errorf("%s is not a `script: ts` page; only TypeScript has types to resolve", in.File)
		}
		var ok bool
		if off, ok = page.Module.ToGenerated(in.Line, in.Column); !ok {
			return nil, resolveOut{}, fmt.Errorf("%s:%d:%d is not inside TypeScript code ({{ }}, {%% %%} or <script lang=\"ts\">)", in.File, in.Line, in.Column)
		}
		path, src = page.Path, page.Module.Source
	case strings.HasSuffix(file, ".ts") && !strings.HasSuffix(file, ".d.ts"):
		path = filepath.Join(s.Root, filepath.FromSlash(file))
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, resolveOut{}, err
		}
		src = string(b)
		if off = tsmap.ByteOffset(src, in.Line-1, 0) + in.Column - 1; in.Line < 1 || in.Column < 1 || off > len(src) {
			return nil, resolveOut{}, fmt.Errorf("%s:%d:%d is outside the file", in.File, in.Line, in.Column)
		}
	default:
		return nil, resolveOut{}, fmt.Errorf("%s: resolve_types reads `script: ts` .gox pages and .ts files", in.File)
	}
	if err := pt.ts.Write(); err != nil {
		return nil, resolveOut{}, err
	}
	l, err := s.lsp(ctx, pt.ts)
	if err != nil {
		return nil, resolveOut{}, err
	}
	line, char := tsmap.LSPPosition(src, off)
	text, err := l.Hover(path, line, char)
	if err != nil {
		s.dropLSP(pt.ts.Dir)
		return nil, resolveOut{}, err
	}
	if text == "" {
		return nil, resolveOut{}, fmt.Errorf("no type at %s:%d:%d", in.File, in.Line, in.Column)
	}
	return nil, resolveOut{Type: text}, nil
}

// lsp returns the project's language server, starting it (and building the
// compiler, if needed) on first use or when the tsconfig changed.
func (s *Server) lsp(ctx context.Context, proj *tsmap.Project) (*tsmap.LSP, error) {
	cfg, err := proj.Config()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	cur := s.lsps[proj.Dir]
	s.mu.Unlock()
	if cur != nil && cur.config == string(cfg) {
		return cur.lsp, nil
	}
	s.dropLSP(proj.Dir)
	tsc, err := executors.TscCommand(ctx, s.Log, true)
	if err != nil {
		return nil, err
	}
	// The server outlives this request; Close stops it.
	l, err := tsmap.StartLSP(context.Background(), tsc, proj.Dir)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lsps == nil {
		s.lsps = map[string]*lspSession{}
	}
	s.lsps[proj.Dir] = &lspSession{lsp: l, config: string(cfg)}
	return l, nil
}

func (s *Server) dropLSP(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur := s.lsps[dir]; cur != nil {
		_ = cur.lsp.Close()
		delete(s.lsps, dir)
	}
}

// --- helpers --------------------------------------------------------------------------

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
