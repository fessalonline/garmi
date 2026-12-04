package generators

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/fessalonline/garmi/internal/workspace"
)

func init() {
	register(Generator{Name: "resource", Short: "Create a wired CRUD resource: MVC pages in a web app, a JSON API in an api app (--web adds pages that call it)", Run: genResource})
}

// appShape is what a resource generates in an app.
type appShape string

const (
	shapeWeb appShape = "web" // pages/ and an *mvc.Views external
	shapeAPI appShape = "api" // a uow.UnitOfWork external, no pages/
)

// appInfo describes a target app for the resource generator.
type appInfo struct {
	proj     *workspace.Project
	shape    appShape
	views    bool // Externals has *mvc.Views
	work     bool // Externals has uow.UnitOfWork
	env      bool // Externals has config.Source
	siteOK   bool // site.go embeds views/ and declares Globals and Data
	mainFile string
}

// genResource generates a complete CRUD feature (see ADR 0005):
//
//   - web app: module, sqlc repository, UoW service, HTML controller and
//     views (MVC);
//   - api app: module, sqlc repository, UoW service and JSON controller;
//   - api app with --web <web-app>: additionally, in the web app, an HTTP
//     client for the api (Store port and adapter), an HTML controller and
//     views.
//
// Every touched app is rewired after the files are written (Plan.After).
func genResource(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	target, err := inspectApp(ctx, proj)
	if err != nil {
		return nil, err
	}
	var web *appInfo
	if o.Web != "" {
		if target.shape != shapeAPI {
			return nil, fmt.Errorf("--web adds pages that call an api app; %s is a web app, so `garmi g resource %s -p %s` already generates pages", proj.Name, o.Name, proj.Name)
		}
		wp, err := ctx.Workspace.MustProject(o.Web)
		if err != nil {
			return nil, err
		}
		if web, err = inspectApp(ctx, wp); err != nil {
			return nil, err
		}
		if web.shape != shapeWeb {
			return nil, fmt.Errorf("--web %s: not a web app (no %s/pages directory)", wp.Name, wp.Rel)
		}
	}
	if target.shape == shapeWeb {
		if err := target.requireWeb(true); err != nil {
			return nil, err
		}
	}
	if web != nil {
		if err := web.requireWeb(false); err != nil {
			return nil, err
		}
		if !web.env {
			return nil, fmt.Errorf("the %s pages read the %s app's URL through config (ADR 0006): %s", web.proj.Name, proj.Name, envMissing(web.mainFile))
		}
	}

	p := &Plan{}
	data, err := resourceData(proj, o.Name)
	if err != nil {
		return nil, err
	}
	data["Explicit"] = o.Explicit
	data["TS"] = o.TS
	if o.TS && target.shape != shapeWeb && web == nil {
		return nil, fmt.Errorf("--ts writes .ts views, which belong to web apps; %s is an api app: add --web <web-app>", proj.Name)
	}
	if err := checkFree(ctx, proj, data); err != nil {
		return nil, err
	}
	if err := resourceModel(ctx, p, proj, data); err != nil {
		return nil, err
	}
	dir := path.Join(proj.Rel, data["Pkg"].(string))
	ctl := dir + "/" + Snake(o.Name) + "_controller"
	if target.shape == shapeWeb {
		data["StoreType"] = "*Service"
		if err := resourceWebFiles(p, proj, dir, ctl, data); err != nil {
			return nil, err
		}
	} else {
		if err := renderAll(p, data, [][2]string{
			{ctl + ".go", "resource/controller_api.go"},
			{ctl + "_test.go", "resource/controller_api_test.go"},
		}); err != nil {
			return nil, err
		}
	}
	touched := []string{proj.Name}

	if web != nil {
		wdata, err := resourceData(web.proj, o.Name)
		if err != nil {
			return nil, err
		}
		if err := checkFree(ctx, web.proj, wdata); err != nil {
			return nil, err
		}
		wdata["ClientMode"] = true
		wdata["StoreType"] = "Store"
		wdata["API"] = proj.Name
		wdata["APIEnv"] = strings.ToUpper(Snake(proj.Name)) + "_URL"
		wdir := path.Join(web.proj.Rel, wdata["Pkg"].(string))
		wctl := wdir + "/" + Snake(o.Name) + "_controller"
		wdata["Explicit"] = o.Explicit
		wdata["TS"] = o.TS
		if o.Explicit {
			if err := p.render(wdir+"/module.go", "resource/module.go", wdata); err != nil {
				return nil, err
			}
		}
		if err := renderAll(p, wdata, [][2]string{
			{wdir + "/domain.go", "resource/domain_client.go"},
			{wdir + "/client.go", "resource/client.go"},
			{wdir + "/client_test.go", "resource/client_test.go"},
		}); err != nil {
			return nil, err
		}
		if err := resourceWebFiles(p, web.proj, wdir, wctl, wdata); err != nil {
			return nil, err
		}
		touched = append(touched, web.proj.Name)
		p.Notes = append(p.Notes,
			fmt.Sprintf("%s calls %s at $%s (default http://localhost:8081); run the two apps on different ports, e.g. add `options: {port: 8081}` to the serve task in %s/project.yaml", web.proj.Name, proj.Name, wdata["APIEnv"], proj.Rel))
	}

	for _, name := range touched {
		app := name
		p.After = append(p.After, AfterStep{
			Describe: "garmi g wire -p " + app,
			Run:      func(c *Context) (*Plan, error) { return genWire(c, Options{Project: app}) },
		})
	}
	if !usesGarmiCheckout(ctx) {
		p.Notes = append(p.Notes, fmt.Sprintf("if %s's go.mod does not require %s yet: cd %s && go get %s@latest", proj.Name, GarmiModule, proj.Rel, GarmiModule))
	}
	p.Notes = append(p.Notes, fmt.Sprintf("apply %s/migrations/*_create_%s.up.sql to your database, then start %s with GARMI_DB_DRIVER and DATABASE_URL set (and the driver imported in cmd/%s/drivers.go)", proj.Rel, data["Table"], proj.Name, proj.Name))
	sortOps(p)
	return p, nil
}

// resourceData extends featureData with the names the resource templates use.
func resourceData(proj *workspace.Project, name string) (map[string]any, error) {
	data := featureData(proj, name)
	plural := Plural(Singular(Kebab(name)))
	words := strings.ReplaceAll(plural, "-", " ")
	data["Route"] = "/" + plural
	data["PluralPascal"] = Pascal(plural)
	data["PluralLower"] = Camel(plural)
	data["PluralWords"] = words
	data["Title"] = strings.ToUpper(words[:1]) + words[1:]
	data["SiteImport"] = proj.GoModule
	data["ClientMode"] = false
	data["Explicit"] = false
	for _, v := range []string{data["EntityLower"].(string), data["PluralLower"].(string)} {
		switch v {
		case "form", "title", "path", "island":
			return nil, fmt.Errorf("resource %q: the view variable %q is reserved; choose another name", name, v)
		}
	}
	return data, nil
}

func checkFree(ctx *Context, proj *workspace.Project, data map[string]any) error {
	dir := path.Join(proj.Rel, data["Pkg"].(string))
	if exists(ctx.Root, dir) {
		return fmt.Errorf("%s already exists; a resource creates a new feature module", dir)
	}
	if exists(ctx.Root, path.Join(proj.Rel, "views", data["Name"].(string))) {
		return fmt.Errorf("%s/views/%s already exists", proj.Rel, data["Name"])
	}
	return nil
}

// resourceModel renders the module, domain, service, sqlc repository and the
// create-table migration.
func resourceModel(ctx *Context, p *Plan, proj *workspace.Project, data map[string]any) error {
	dir := path.Join(proj.Rel, data["Pkg"].(string))
	if data["Explicit"].(bool) {
		if err := p.render(dir+"/module.go", "resource/module.go", data); err != nil {
			return err
		}
	}
	if err := renderAll(p, data, [][2]string{
		{dir + "/domain.go", "resource/domain.go"},
		{dir + "/service.go", "resource/service.go"},
		{dir + "/service_test.go", "resource/service_test.go"},
		{dir + "/repository_sqlc.go", "resource/repository_sqlc.go"},
		{dir + "/sqlcdb/db.go", "repository/sqlcdb_db.go"},
		{dir + "/sqlcdb/models.go", "repository/sqlcdb_models.go"},
		{dir + "/sqlcdb/queries.sql.go", "resource/sqlcdb_queries.sql.go"},
		{dir + "/sql/schema.sql", "repository/schema.sql"},
		{dir + "/sql/queries.sql", "resource/queries.sql"},
		{dir + "/sqlc.yaml", "repository/sqlc.yaml"},
	}); err != nil {
		return err
	}
	now := ctx.Now().UTC()
	base := fmt.Sprintf("%s/migrations/%s_create_%s", proj.Rel, now.Format("20060102150405"), data["Table"])
	mdata := map[string]any{"Table": data["Table"], "Timestamp": now.Format("2006-01-02T15:04:05Z")}
	return renderAll(p, mdata, [][2]string{
		{base + ".up.sql", "resource/migration_up.sql"},
		{base + ".down.sql", "resource/migration_down.sql"},
	})
}

// resourceWebFiles renders the HTML controller, its test, the ViewSet and
// the views of a web app.
func resourceWebFiles(p *Plan, proj *workspace.Project, dir, ctl string, data map[string]any) error {
	views := path.Join(proj.Rel, "views", data["Name"].(string))
	ext := tmplExt(data["TS"] == true)
	if data["TS"] == true && !testsCompileTS(proj) {
		p.Notes = append(p.Notes, fmt.Sprintf("%s's .ts views compile with `garmi run ssr %s`; run it before `go test` (or add `dependsOn: [ssr]` to the test task in %s/project.yaml)", proj.Name, proj.Name, proj.Rel))
	}
	return renderAll(p, data, [][2]string{
		{ctl + ".go", "resource/controller_web.go"},
		{ctl + "_test.go", "resource/controller_web_test.go"},
		{dir + "/views.go", "resource/views.go"},
		{views + "/index" + ext, "resource/view_index" + ext},
		{views + "/show" + ext, "resource/view_show" + ext},
		{views + "/form" + ext, "resource/view_form" + ext},
	})
}

// inspectApp classifies an app by its layout and its composition root.
func inspectApp(ctx *Context, proj *workspace.Project) (*appInfo, error) {
	if proj.Config != nil && proj.Config.Kind == "lib" {
		return nil, fmt.Errorf("resource needs an api or web app; %s is a lib", proj.Name)
	}
	if proj.GoModule == "" {
		return nil, fmt.Errorf("project %s has no go.mod", proj.Name)
	}
	info := &appInfo{proj: proj, mainFile: path.Join(proj.Rel, "cmd", proj.Name, "main.go")}
	pkgs, err := parseProject(ctx.Root, proj)
	if err != nil {
		return nil, err
	}
	mainPkg := pkgs[proj.GoModule+"/cmd/"+proj.Name]
	if mainPkg == nil || mainPkg.name != "main" {
		return nil, fmt.Errorf("resource needs an api or web app; %s has no composition root at %s", proj.Name, info.mainFile)
	}
	ext, err := findExternals(mainPkg)
	if err != nil {
		return nil, err
	}
	for _, e := range ext {
		switch {
		case e.Type.Path == mvcImport && e.Type.Name == "Views" && e.Type.Ptr:
			info.views = true
		case e.Type.Path == GarmiModule+"/pkg/uow" && e.Type.Name == "UnitOfWork" && !e.Type.Ptr:
			info.work = true
		case isEnvExternal(e):
			info.env = true
		}
	}
	site, _ := readFile(ctx.Root, path.Join(proj.Rel, "site.go"))
	info.siteOK = strings.Contains(string(site), "views") && strings.Contains(string(site), "var Globals") && strings.Contains(string(site), "func Data(")
	switch {
	case exists(ctx.Root, path.Join(proj.Rel, "pages")):
		info.shape = shapeWeb
	case info.work:
		info.shape = shapeAPI
	default:
		return nil, fmt.Errorf("resource needs an api app (a uow.UnitOfWork field in Externals, %s) or a web app (a pages/ directory); %s is neither", info.mainFile, proj.Name)
	}
	return info, nil
}

// requireWeb checks that a web app was generated (or updated) for
// controller-rendered views; needDB also requires the database externals.
func (a *appInfo) requireWeb(needDB bool) error {
	var missing []string
	if !a.views {
		missing = append(missing, "a `Views *mvc.Views` field in Externals, filled from mvc.Load(... ViewSets: ViewSets() ...) before Build")
	}
	if needDB && !a.work {
		missing = append(missing, "`DB uow.DBTX` and `Work uow.UnitOfWork` fields in Externals (see openDB in a newly generated web app)")
	}
	if !a.siteOK {
		missing = append(missing, fmt.Sprintf("%s/site.go embedding views (`//go:embed pages layouts all:views`) and declaring Globals and Data", a.proj.Rel))
	}
	if len(missing) == 0 {
		return nil
	}
	return errors.New(a.proj.Name + " is a web app from before controller-rendered views (ADR 0005). Add:\n  - " +
		strings.Join(missing, "\n  - ") + "\nor compare with a new app: `garmi g app <name> --kind=web --dry-run` shows the current template")
}

// configImport is the package of config.Source, the Env external.
const configImport = GarmiModule + "/pkg/config"

// isEnvExternal reports whether an Externals field is a config.Source.
func isEnvExternal(e externalField) bool {
	return e.Type.Path == configImport && e.Type.Name == "Source" && !e.Type.Ptr
}

// envMissing explains how to add the Env external to an app from before
// ADR 0006.
func envMissing(mainFile string) string {
	return mainFile + " has no `Env config.Source` field in Externals. Add the field, then in run():\n" +
		"  dotenv, err := config.DotEnv(\".env\")\n  if err != nil {\n  \treturn err\n  }\n" +
		"  env := config.Layered(config.OS(), dotenv)\n" +
		"and pass Env: env to Build (import " + configImport + ").\n" +
		"Compare with a new app: `garmi g app <name> --dry-run` shows the current template"
}

// testsCompileTS reports whether the project's test task runs ssr first, as
// in apps generated with --ts.
func testsCompileTS(proj *workspace.Project) bool {
	if proj.Config == nil {
		return false
	}
	t, ok := proj.Config.Tasks["test"]
	return ok && slices.Contains(t.DependsOn, "ssr")
}
