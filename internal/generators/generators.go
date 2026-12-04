package generators

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/fessalonline/garmi/internal/workspace"
)

func init() {
	register(Generator{Name: "workspace", Short: "Create a workspace (used by `garmi new`)", Run: genWorkspace})
	register(Generator{Name: "app", Short: "Create a project: --kind api (default), web or lib", Run: genApp})
	register(Generator{Name: "module", Short: "Create a feature module, inferred by `garmi g wire` (--explicit for a module.go, --with-repository for a sqlc repository and UnitOfWork service)", Run: genModule})
	register(Generator{Name: "controller", Short: "Create a controller with //go:route handlers in a module", Run: genController})
	register(Generator{Name: "service", Short: "Create a service provider in a module", Run: genService})
	register(Generator{Name: "page", Short: "Create a .gox page in a web app", Run: genPage})
	register(Generator{Name: "repository", Short: "Create a repository adapter (--engine sqlc|ent|gorm)", Run: genRepository})
	register(Generator{Name: "migration", Short: "Create timestamped up/down SQL migration files", Run: genMigration})
	register(Generator{Name: "wire", Short: "Generate explicit constructor wiring, route registration and OpenAPI for an app", Run: genWire})
}

// --- workspace --------------------------------------------------------------

var aiTargets = map[string]bool{"claude": true, "cursor": true, "copilot": true, "codex": true}

func genWorkspace(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	for _, t := range o.AITargets {
		if !aiTargets[t] {
			return nil, fmt.Errorf("unknown AI target %q (want claude, cursor, copilot or codex)", t)
		}
	}
	garmiPath := ""
	if o.GarmiPath != "" {
		abs, err := filepath.Abs(o.GarmiPath)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(ctx.Root, abs)
		if err != nil {
			return nil, err
		}
		garmiPath = filepath.ToSlash(rel)
		if !strings.HasPrefix(garmiPath, ".") {
			garmiPath = "./" + garmiPath
		}
	}
	data := map[string]any{"Name": o.Name, "GoVersion": GoVersion, "GarmiPath": garmiPath, "AITargets": o.AITargets}
	p := &Plan{}
	for path, tmpl := range map[string]string{
		"go.work":       "workspace/go.work",
		"garmi.yaml":    "workspace/garmi.yaml",
		"garmi-ai.yaml": "workspace/garmi-ai.yaml",
		".gitignore":    "workspace/gitignore",
		"AGENTS.md":     "workspace/AGENTS.md",
	} {
		if err := p.render(path, tmpl, data); err != nil {
			return nil, err
		}
	}
	sortOps(p)
	if garmiPath == "" {
		p.Notes = append(p.Notes, "go.work does not reference a local Garmi checkout; pass --garmi-path to build against one")
	}
	return p, nil
}

// --- app -----------------------------------------------------------------------

func genApp(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	kind := o.Kind
	if kind == "" {
		kind = "api"
	}
	if kind != "api" && kind != "web" && kind != "lib" {
		return nil, fmt.Errorf("--kind must be api, web or lib, got %q", kind)
	}
	name := Kebab(o.Name)
	rel := "apps/" + name
	if kind == "lib" {
		rel = "libs/" + name
	}
	if _, ok := ctx.Workspace.Project(name); ok {
		return nil, fmt.Errorf("project %q already exists", name)
	}
	modPath := o.ModulePath
	if modPath == "" {
		modPath = PkgName(filepath.Base(ctx.Root)) + "/" + rel
	}
	if o.TS && kind != "web" {
		return nil, fmt.Errorf("--ts writes .ts pages and layouts, which belong to web apps; use --kind=web")
	}
	data := map[string]any{
		"Name": name, "Kind": kind, "GoVersion": GoVersion, "ProjectModule": modPath,
		"Pkg": PkgName(name), "Title": Pascal(name), "TS": o.TS,
	}
	p := &Plan{}
	if kind == "lib" {
		for _, f := range [][2]string{
			{rel + "/go.mod", "app/go.mod"},
			{rel + "/project.yaml", "app/project_lib.yaml"},
			{rel + "/" + PkgName(name) + ".go", "app/lib.go"},
			{rel + "/" + PkgName(name) + "_test.go", "app/lib_test.go"},
		} {
			if err := p.render(f[0], f[1], data); err != nil {
				return nil, err
			}
		}
		work, err := readFile(ctx.Root, workspace.GoWorkFile)
		if err != nil {
			return nil, fmt.Errorf("reading go.work: %w", err)
		}
		p.update(workspace.GoWorkFile, AddGoWorkUse(work, rel))
		return p, nil
	}
	files := [][2]string{
		{rel + "/go.mod", "app/go.mod"},
		{rel + "/project.yaml", "app/project.yaml"},
		{rel + "/cmd/" + name + "/main.go", "app/main_" + kind + ".go"},
		{rel + "/cmd/" + name + "/config.go", "app/config.go"},
		{rel + "/cmd/" + name + "/wire_gen.go", "app/wire_gen_empty.go"},
	}
	if kind == "web" {
		files = append(files,
			[2]string{rel + "/site.go", "app/site.go"},
			[2]string{rel + "/site_test.go", "app/site_test.go"},
			[2]string{rel + "/layouts/main" + tmplExt(o.TS), "app/layout_main" + tmplExt(o.TS)},
			[2]string{rel + "/pages/index" + tmplExt(o.TS), "app/page_index" + tmplExt(o.TS)},
			[2]string{rel + "/views/.keep", "app/views_keep"},
		)
	}
	for _, f := range files {
		if err := p.render(f[0], f[1], data); err != nil {
			return nil, err
		}
	}
	work, err := readFile(ctx.Root, workspace.GoWorkFile)
	if err != nil {
		return nil, fmt.Errorf("reading go.work: %w", err)
	}
	p.update(workspace.GoWorkFile, AddGoWorkUse(work, rel))
	if o.TS {
		p.After = append(p.After, AfterStep{
			Describe: "garmi g wire -p " + name,
			Run:      func(c *Context) (*Plan, error) { return genWire(c, Options{Project: name}) },
		})
		p.Notes = append(p.Notes, fmt.Sprintf("the .ts templates compile with the native TypeScript 7.1 compiler: `garmi run ssr %s` (the first run builds it with Go)", name))
	}
	if !usesGarmiCheckout(ctx) {
		p.Notes = append(p.Notes, fmt.Sprintf("%s imports %s: run `cd %s && go get %s@latest` before building, or use a workspace created with --garmi-path", rel, GarmiModule, rel, GarmiModule))
	}
	return p, nil
}

// usesGarmiCheckout reports whether go.work uses a local checkout of the
// Garmi module (garmi new --garmi-path), which then provides its packages.
func usesGarmiCheckout(ctx *Context) bool {
	if ctx.Workspace == nil {
		return false
	}
	for _, use := range ctx.Workspace.GoWorkUse {
		mod, err := readFile(ctx.Root, path.Join(use, "go.mod"))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(mod), "\n") {
			if f := strings.Fields(line); len(f) == 2 && f[0] == "module" && strings.Trim(f[1], `"`) == GarmiModule {
				return true
			}
		}
	}
	return false
}

// --- module ------------------------------------------------------------------

func genModule(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	if proj.GoModule == "" {
		return nil, fmt.Errorf("project %s has no go.mod", proj.Name)
	}
	pkg := PkgName(o.Name)
	dir := path.Join(proj.Rel, pkg)
	if exists(ctx.Root, dir) {
		return nil, fmt.Errorf("module %q already exists at %s", o.Name, dir)
	}
	data := featureData(proj, o.Name)
	data["WithRepository"] = o.WithRepository
	data["Explicit"] = o.Explicit
	p := &Plan{}
	if o.Explicit {
		if err := p.render(dir+"/module.go", "module/module.go", data); err != nil {
			return nil, err
		}
	}
	if o.WithRepository {
		engine := o.Engine
		if engine == "" {
			engine = "sqlc"
		}
		if engine != "sqlc" {
			return nil, errors.New("--with-repository scaffolds the default sqlc engine; add other engines with `garmi g repository --engine ent|gorm`")
		}
		for _, f := range [][2]string{
			{dir + "/domain.go", "module/domain.go"},
			{dir + "/service.go", "module/service_repo.go"},
			{dir + "/service_test.go", "module/service_repo_test.go"},
		} {
			if err := p.render(f[0], f[1], data); err != nil {
				return nil, err
			}
		}
		if err := sqlcFiles(p, dir, data); err != nil {
			return nil, err
		}
	} else {
		for _, f := range [][2]string{
			{dir + "/service.go", "module/service.go"},
			{dir + "/service_test.go", "module/service_test.go"},
		} {
			if err := p.render(f[0], f[1], data); err != nil {
				return nil, err
			}
		}
	}
	if o.Explicit {
		p.Notes = append(p.Notes, fmt.Sprintf("run `garmi g wire --project %s` to wire the module into the app", proj.Name))
	} else {
		p.Notes = append(p.Notes, "the module is inferred into module_gen.go; mark what other modules may use with //go:expose")
		addWireStep(ctx, p, proj)
	}
	return p, nil
}

func featureData(proj *workspace.Project, name string) map[string]any {
	pkg := PkgName(name)
	entity := Pascal(Singular(Kebab(name)))
	return map[string]any{
		"Name": Kebab(name), "Pkg": pkg, "Pascal": Pascal(name), "Entity": entity,
		"EntityLower": strings.ToLower(entity[:1]) + entity[1:], "Table": Snake(Plural(Singular(Kebab(name)))),
		"FeatureImport": proj.GoModule + "/" + pkg, "Project": proj.Name,
	}
}

func sqlcFiles(p *Plan, dir string, data map[string]any) error {
	for _, f := range [][2]string{
		{dir + "/repository_sqlc.go", "repository/repository_sqlc.go"},
		{dir + "/sqlcdb/db.go", "repository/sqlcdb_db.go"},
		{dir + "/sqlcdb/models.go", "repository/sqlcdb_models.go"},
		{dir + "/sqlcdb/queries.sql.go", "repository/sqlcdb_queries.sql.go"},
		{dir + "/sql/schema.sql", "repository/schema.sql"},
		{dir + "/sql/queries.sql", "repository/queries.sql"},
		{dir + "/sqlc.yaml", "repository/sqlc.yaml"},
	} {
		if err := p.render(f[0], f[1], data); err != nil {
			return err
		}
	}
	return nil
}

// --- repository ------------------------------------------------------------

func genRepository(ctx *Context, o Options) (*Plan, error) {
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	module := o.Module
	if module == "" {
		module = o.Name
	}
	dir, err := moduleDir(ctx.Workspace, proj, module)
	if err != nil {
		return nil, err
	}
	engine := o.Engine
	if engine == "" {
		engine = "sqlc"
	}
	data := featureData(proj, module)
	p := &Plan{}
	if !hasRepositoryPort(ctx.Root, dir) {
		if err := p.render(dir+"/repository.go", "repository/port.go", data); err != nil {
			return nil, err
		}
	}
	var provider string
	switch engine {
	case "sqlc":
		if exists(ctx.Root, dir+"/repository_sqlc.go") {
			return nil, fmt.Errorf("%s/repository_sqlc.go already exists", dir)
		}
		if err := sqlcFiles(p, dir, data); err != nil {
			return nil, err
		}
		provider = "NewRepository"
		p.Notes = append(p.Notes, "the sqlcdb package follows sqlc's output layout; edit sql/*.sql and run `sqlc generate` to regenerate it")
	case "ent":
		if err := p.render(dir+"/repository_ent.go", "repository/repository_ent.go", data); err != nil {
			return nil, err
		}
		if err := p.render(dir+"/ent/schema/"+Snake(data["Entity"].(string))+".go", "repository/ent_schema.go", data); err != nil {
			return nil, err
		}
		provider = "NewEntRepository"
		p.Notes = append(p.Notes, fmt.Sprintf("Ent is opt-in: run `go get entgo.io/ent@latest` and `go run entgo.io/ent/cmd/ent generate ./ent/schema` in %s before building; add *ent.Client to Externals in cmd/%s/main.go", dir, proj.Name))
	case "gorm":
		if err := p.render(dir+"/repository_gorm.go", "repository/repository_gorm.go", data); err != nil {
			return nil, err
		}
		provider = "NewGormRepository"
		p.Notes = append(p.Notes, fmt.Sprintf("GORM is opt-in and carries a performance tax: run `go get gorm.io/gorm@latest` in %s and add *gorm.DB to Externals in cmd/%s/main.go", proj.Rel, proj.Name))
	default:
		return nil, fmt.Errorf("--engine must be sqlc, ent or gorm, got %q", engine)
	}
	if err := addProvider(ctx, p, dir, "Providers", provider); err != nil {
		return nil, err
	}
	p.Notes = append(p.Notes, "only one Repository provider may be registered per module; remove the old adapter's provider when switching engines")
	return p, nil
}

func hasRepositoryPort(root, dir string) bool {
	for _, f := range []string{"domain.go", "repository.go"} {
		b, err := readFile(root, dir+"/"+f)
		if err == nil && bytes.Contains(b, []byte("type Repository interface")) {
			return true
		}
	}
	return false
}

// addProvider adds item to a list of the feature's hand-written module.go.
// An inferred module (no module.go) needs no edit: `garmi g wire` finds the
// constructor itself.
func addProvider(ctx *Context, p *Plan, dir, field, item string) error {
	src, err := readFile(ctx.Root, dir+"/module.go")
	planned := false
	// Apply to the latest planned content if module.go is already in the plan.
	for _, op := range p.Ops {
		if op.Path == dir+"/module.go" {
			src, planned = op.Content, true
		}
	}
	if !planned && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if !planned && err != nil {
		return err
	}
	out, changed, err := AddToModuleList(src, field, item)
	if err != nil {
		return fmt.Errorf("%s/module.go: %w", dir, err)
	}
	if changed {
		p.update(dir+"/module.go", out)
	}
	return nil
}

// --- controller ----------------------------------------------------------------

func genController(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	module := o.Module
	if module == "" {
		module = o.Name
	}
	dir, err := moduleDir(ctx.Workspace, proj, module)
	if err != nil {
		return nil, err
	}
	data := featureData(proj, module)
	data["Name"] = Kebab(o.Name)
	data["Pascal"] = Pascal(o.Name)
	data["Route"] = "/" + Kebab(o.Name)
	data["Explicit"] = explicitModule(ctx.Root, dir)
	svc, _ := readFile(ctx.Root, dir+"/service.go")
	crud := bytes.Contains(svc, []byte("func (s *Service) Get(")) && bytes.Contains(svc, []byte("func (s *Service) Create("))
	data["HasHello"] = bytes.Contains(svc, []byte("func (s *Service) Hello("))
	file := dir + "/" + Snake(o.Name) + "_controller.go"
	tmpl := "controller/controller_basic.go"
	if crud {
		tmpl = "controller/controller_crud.go"
		data["Route"] = "/" + Kebab(Plural(Singular(Kebab(o.Name))))
	}
	p := &Plan{}
	if err := p.render(file, tmpl, data); err != nil {
		return nil, err
	}
	if err := addProvider(ctx, p, dir, "Controllers", "New"+Pascal(o.Name)+"Controller"); err != nil {
		return nil, err
	}
	if data["Explicit"].(bool) {
		p.Notes = append(p.Notes, fmt.Sprintf("run `garmi g wire --project %s` to generate route registration", proj.Name))
	} else {
		addWireStep(ctx, p, proj)
	}
	return p, nil
}

// --- service -------------------------------------------------------------------

func genService(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	dir, err := moduleDir(ctx.Workspace, proj, o.Module)
	if err != nil {
		return nil, err
	}
	data := featureData(proj, o.Module)
	data["Pascal"] = Pascal(o.Name)
	data["Module"] = Kebab(o.Module)
	data["Explicit"] = explicitModule(ctx.Root, dir)
	p := &Plan{}
	if err := p.render(dir+"/"+Snake(o.Name)+"_service.go", "service/service.go", data); err != nil {
		return nil, err
	}
	if err := addProvider(ctx, p, dir, "Providers", "New"+Pascal(o.Name)+"Service"); err != nil {
		return nil, err
	}
	if !data["Explicit"].(bool) {
		p.Notes = append(p.Notes, fmt.Sprintf("New%sService is generated in new_gen.go; mark the type //go:expose for other modules to use it", Pascal(o.Name)))
		addWireStep(ctx, p, proj)
	}
	return p, nil
}

// --- page ------------------------------------------------------------------------

var pageName = regexp.MustCompile(`^([a-z0-9][a-z0-9-]*|\[[A-Za-z_][A-Za-z0-9_]*\])(/([a-z0-9][a-z0-9-]*|\[[A-Za-z_][A-Za-z0-9_]*\]))*$`)

func genPage(ctx *Context, o Options) (*Plan, error) {
	if !pageName.MatchString(o.Name) {
		return nil, fmt.Errorf("invalid page name %q: use lower-case path segments, with [param] for dynamic segments (e.g. users/[id])", o.Name)
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	if !exists(ctx.Root, proj.Rel+"/pages") {
		return nil, fmt.Errorf("project %s has no pages/ directory; pages belong to web apps (`garmi g app <name> --kind web`)", proj.Name)
	}
	file := o.Name + tmplExt(o.TS)
	other := o.Name + tmplExt(!o.TS)
	if exists(ctx.Root, proj.Rel+"/pages/"+other) {
		return nil, fmt.Errorf("pages/%s already serves this route", other)
	}
	route := "/" + o.Name
	for _, seg := range strings.Split(o.Name, "/") {
		if strings.HasPrefix(seg, "[") {
			route = strings.Replace(route, seg, ":"+strings.Trim(seg, "[]"), 1)
		}
	}
	route = strings.TrimSuffix(strings.TrimSuffix(route, "/index"), "index")
	if route == "" {
		route = "/"
	}
	p := &Plan{}
	propsImport := "./props.gen"
	if n := strings.Count(o.Name, "/"); n > 0 {
		propsImport = strings.Repeat("../", n) + "props.gen"
	}
	if err := p.render(proj.Rel+"/pages/"+file, "page/page"+tmplExt(o.TS), map[string]any{"File": file, "Route": route, "PropsImport": propsImport}); err != nil {
		return nil, err
	}
	if o.TS {
		app := proj.Name
		p.After = append(p.After, AfterStep{
			Describe: "garmi g wire -p " + app,
			Run:      func(c *Context) (*Plan, error) { return genWire(c, Options{Project: app}) },
		})
	}
	return p, nil
}

// --- migration ----------------------------------------------------------------

func genMigration(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	now := ctx.Now().UTC()
	base := fmt.Sprintf("%s/migrations/%s_%s", proj.Rel, now.Format("20060102150405"), Snake(o.Name))
	data := map[string]any{"Name": Snake(o.Name), "Timestamp": now.Format("2006-01-02T15:04:05Z")}
	p := &Plan{}
	if err := p.render(base+".up.sql", "migration/up.sql", data); err != nil {
		return nil, err
	}
	if err := p.render(base+".down.sql", "migration/down.sql", data); err != nil {
		return nil, err
	}
	return p, nil
}

func sortOps(p *Plan) {
	for i := 1; i < len(p.Ops); i++ {
		for j := i; j > 0 && p.Ops[j].Path < p.Ops[j-1].Path; j-- {
			p.Ops[j], p.Ops[j-1] = p.Ops[j-1], p.Ops[j]
		}
	}
}

// tmplExt is the extension of a page, view or layout: .ts with --ts
// (ADR 0008), .gox otherwise.
func tmplExt(ts bool) string {
	if ts {
		return ".ts"
	}
	return ".gox"
}
