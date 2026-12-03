package generators

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/fessalonline/garmi/internal/workspace"
)

func init() {
	register(Generator{Name: "middleware", Short: "Create middleware in a module: --template basic (before/after), guard (policy port) or recover (panics to 500)", Run: genMiddleware})
}

// Middleware flavours: how generated code answers, by kind of project.
const (
	flavourAPI   = "api"   // JSON error bodies
	flavourWeb   = "web"   // HTML pages and redirects
	flavourPlain = "plain" // libraries: plain-text http.Error
)

// genMiddleware generates a provider whose type has a Wrap method (ADR 0006).
func genMiddleware(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	tmpl := o.Template
	if tmpl == "" {
		tmpl = "basic"
	}
	if tmpl != "basic" && tmpl != "guard" && tmpl != "recover" {
		return nil, fmt.Errorf("--template must be basic, guard or recover, got %q", tmpl)
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	flavour, err := projectFlavour(ctx, proj, "middleware")
	if err != nil {
		return nil, err
	}
	dir, err := moduleDir(ctx.Workspace, proj, o.Module)
	if err != nil {
		return nil, err
	}
	data := featureData(proj, o.Module)
	typ := Pascal(o.Name)
	data["Name"] = Kebab(o.Name)
	data["Type"] = typ
	data["Lower"] = Camel(o.Name)
	data["Field"] = fieldName(data["Pkg"].(string), typ)
	data["Flavour"] = flavour
	data["DeclareUnauthenticated"] = !declaresVar(ctx, dir, "ErrUnauthenticated")
	data["DeclareForbidden"] = !declaresVar(ctx, dir, "ErrForbidden")

	file := dir + "/" + Snake(o.Name)
	p := &Plan{}
	if err := renderAll(p, data, [][2]string{
		{file + ".go", "middleware/" + tmpl + ".go"},
		{file + "_test.go", "middleware/" + tmpl + "_test.go"},
	}); err != nil {
		return nil, err
	}
	if tmpl == "guard" {
		if err := addProvider(ctx, p, dir, "Providers", "NewDeny"+typ+"Policy"); err != nil {
			return nil, err
		}
	}
	if err := addProvider(ctx, p, dir, "Providers", "New"+typ); err != nil {
		return nil, err
	}
	share := fmt.Sprintf("after marking New%s //go:expose (the importing module is inferred, or lists %s.Module in its Imports)", typ, data["Pkg"])
	where := dir
	if explicitModule(ctx.Root, dir) {
		share = fmt.Sprintf("after adding New%s to Exports here and %s.Module to that module's Imports", typ, data["Pkg"])
		where = dir + "/module.go"
	}
	p.Notes = append(p.Notes,
		fmt.Sprintf("app-wide: in cmd/<app>/main.go, call router.Use(container.%s.Wrap) before container.RegisterRoutes(router); Use applies to routes registered after it", data["Field"]),
		fmt.Sprintf("one controller or route: add `//go:use %s` to the controller type or a //go:route method in %s; from another module, `//go:use %s.%s` %s",
			typ, dir, data["Pkg"], typ, share))
	if tmpl == "guard" {
		p.Notes = append(p.Notes, fmt.Sprintf("the guard denies everything until you replace NewDeny%sPolicy (in %s) with a real %sPolicy adapter", typ, where, typ))
	}
	addWireStep(ctx, p, proj)
	return p, nil
}

// projectFlavour classifies a project for generators that write HTTP code.
// Mobile apps are refused: their native APIs go through an injected
// mobile.Capabilities, not HTTP handlers.
func projectFlavour(ctx *Context, proj *workspace.Project, what string) (string, error) {
	if proj.GoModule == "" {
		return "", fmt.Errorf("project %s has no go.mod", proj.Name)
	}
	if isMobile(proj) {
		return "", fmt.Errorf("%s is a mobile app: %s belongs to api, web or lib projects; native APIs go only through an injected mobile.Capabilities", proj.Name, what)
	}
	switch {
	case proj.Config != nil && proj.Config.Kind == "lib":
		return flavourPlain, nil
	case exists(ctx.Root, path.Join(proj.Rel, "pages")):
		return flavourWeb, nil
	}
	return flavourAPI, nil
}

// isMobile reports whether the project builds a mobile app (it declares an
// ios or android task).
func isMobile(proj *workspace.Project) bool {
	if proj.Config == nil {
		return false
	}
	_, ios := proj.Config.Tasks["ios"]
	_, android := proj.Config.Tasks["android"]
	return ios || android
}

// declaresVar reports whether a non-test file of the package in dir assigns
// a package-level name (a var or const declaration).
func declaresVar(ctx *Context, dir, name string) bool {
	re := regexp.MustCompile(`(?m)^\s*(var\s+|const\s+)?` + regexp.QuoteMeta(name) + `\s*(=|\s+\S+\s*=)`)
	entries, err := readDir(ctx.Root, dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !strings.HasSuffix(e, ".go") || strings.HasSuffix(e, "_test.go") {
			continue
		}
		if b, err := readFile(ctx.Root, dir+"/"+e); err == nil && re.Match(b) {
			return true
		}
	}
	return false
}

// addWireStep runs `garmi g wire` for a project after the plan is written.
// For a library, wire writes only the inferred modules; the apps that import
// it rewire their own constructors.
func addWireStep(ctx *Context, p *Plan, proj *workspace.Project) {
	lib := proj.Config != nil && proj.Config.Kind == "lib"
	if !exists(ctx.Root, path.Join(proj.Rel, "cmd", proj.Name, "main.go")) && !lib {
		p.Notes = append(p.Notes, fmt.Sprintf("%s has no composition root; run `garmi g wire` in the apps that import this module", proj.Name))
		return
	}
	name := proj.Name
	p.After = append(p.After, AfterStep{
		Describe: "garmi g wire -p " + name,
		Run:      func(c *Context) (*Plan, error) { return genWire(c, Options{Project: name}) },
	})
}
