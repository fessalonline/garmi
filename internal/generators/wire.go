package generators

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/fessalonline/garmi/internal/modinfer"
	"github.com/fessalonline/garmi/internal/propsgen"
	"github.com/fessalonline/garmi/internal/workspace"
	"github.com/fessalonline/garmi/pkg/routing"
)

// typeRef is a canonical reference to a Go type: [*]path.Name, or a
// predeclared name with an empty path.
type typeRef struct {
	Ptr  bool
	Path string
	Name string
}

func (t typeRef) key() string {
	s := t.Path + "." + t.Name
	if t.Path == "" {
		s = t.Name
	}
	if t.Ptr {
		return "*" + s
	}
	return s
}

type ctor struct {
	Ident   string // constructor function name
	Params  []typeRef
	Result  typeRef
	HasErr  bool
	Feature *wireFeature
	Var     string // variable name in generated code
	Field   string // Container field name
	IsCtl   bool
}

type wireFeature struct {
	ImportPath string
	Dir        string // workspace-relative
	Pkg        string // package name
	ModName    string
	Imports    []string // import paths of imported features
	Providers  []*ctor
	Controls   []*ctor
	Exports    map[string]bool // exported result type keys
	Routes     []routing.RouteSpec
	HasViews   bool                 // declares `var Views = mvc.ViewSet{...}`
	Files      map[string]*ast.File // by base name, to resolve //go:use entries
}

// useParam is one middleware parameter of a generated Register…Routes
// function: a distinct //go:use type of one controller.
type useParam struct {
	Type  typeRef
	Param string // parameter name in routes_gen.go
	Expr  string // argument in wire_gen.go: c.<Field> or c.ext.<Name>
}

// controllerUses holds, for one controller, its middleware parameters and,
// per route method, the parameters that wrap it in order.
type controllerUses struct {
	Params []useParam
	Routes map[string][]string // method -> parameter names
}

// mvcImport is the package of mvc.ViewSet and mvc.Views.
const mvcImport = GarmiModule + "/pkg/mvc"

type parsedPkg struct {
	importPath string
	dir        string
	name       string
	files      []*ast.File
	fileByName map[string]*ast.File // by base name
	fset       *token.FileSet
}

func genWire(ctx *Context, o Options) (*Plan, error) {
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	if proj.GoModule == "" {
		return nil, fmt.Errorf("project %s has no go.mod", proj.Name)
	}
	mainRel := path.Join(proj.Rel, "cmd", proj.Name)
	pkgs, err := parseProject(ctx.Root, proj)
	if err != nil {
		return nil, err
	}
	p := &Plan{}
	if err := inferModules(proj, pkgs, p, o.Explain); err != nil {
		return nil, err
	}
	if err := writeProps(proj, pkgs, p); err != nil {
		return nil, err
	}
	mainPkg := pkgs[proj.GoModule+"/cmd/"+proj.Name]
	if mainPkg == nil || mainPkg.name != "main" {
		if proj.Config != nil && proj.Config.Kind == "lib" {
			// A library has no composition root: write its inferred modules
			// only; the apps that import it wire their constructors.
			p.Notes = append(p.Notes, fmt.Sprintf("%s is a library: wrote its inferred modules only; run `garmi g wire` in the apps that import it", proj.Name))
			return p, nil
		}
		return nil, fmt.Errorf("composition root %s (package main) not found", mainRel)
	}
	externals, err := findExternals(mainPkg)
	if err != nil {
		return nil, err
	}

	var feats []*wireFeature
	byPath := map[string]*wireFeature{}
	for _, ip := range sortedKeys(pkgs) {
		pk := pkgs[ip]
		f, err := parseFeature(ctx.Root, pk)
		if err != nil {
			return nil, err
		}
		if f != nil {
			feats = append(feats, f)
			byPath[f.ImportPath] = f
		}
	}
	order, err := featureOrder(feats, byPath)
	if err != nil {
		return nil, err
	}

	// Resolve constructors in dependency order.
	extByKey := map[string]string{}
	for _, e := range externals {
		extByKey[e.Type.key()] = "ext." + e.Name
	}
	exportsOf := map[string]map[string]string{} // feature -> type key -> var
	usedVars := map[string]bool{"c": true, "ext": true, "err": true, "r": true}
	var steps []*ctor
	finalVisible := map[*wireFeature]map[string]string{}
	for _, f := range order {
		visible := map[string]string{}
		for k, v := range extByKey {
			visible[k] = v
		}
		for _, ip := range f.Imports {
			for k, v := range exportsOf[ip] {
				visible[k] = v
			}
		}
		pending := append(append([]*ctor{}, f.Providers...), f.Controls...)
		for len(pending) > 0 {
			progress := false
			var rest []*ctor
			for _, c := range pending {
				ok := true
				for _, prm := range c.Params {
					if _, has := visible[prm.key()]; !has {
						ok = false
					}
				}
				if !ok {
					rest = append(rest, c)
					continue
				}
				c.Var = uniqueVar(Camel(f.Pkg)+Pascal(c.Result.Name), usedVars)
				c.Field = fieldName(f.Pkg, c.Result.Name)
				if !c.IsCtl {
					visible[c.Result.key()] = c.Var
				}
				steps = append(steps, c)
				progress = true
			}
			if !progress {
				var msgs []string
				for _, c := range rest {
					var missing []string
					for _, prm := range c.Params {
						if _, has := visible[prm.key()]; !has {
							missing = append(missing, prm.key())
						}
					}
					msgs = append(msgs, fmt.Sprintf("%s.%s needs %s", f.Pkg, c.Ident, strings.Join(missing, ", ")))
				}
				return nil, fmt.Errorf("g wire: cannot resolve constructors in module %q:\n  %s\nprovide them in the module, export them from an imported module, or add a field of that type to Externals in %s/main.go",
					f.ModName, strings.Join(msgs, "\n  "), mainRel)
			}
			pending = rest
		}
		finalVisible[f] = visible
		exportsOf[f.ImportPath] = map[string]string{}
		for _, c := range f.Providers {
			if f.Exports[c.Result.key()] {
				exportsOf[f.ImportPath][c.Result.key()] = c.Var
			}
		}
	}

	uses, usesExt, err := resolveUses(ctx.Root, pkgs, feats, finalVisible, steps)
	if err != nil {
		return nil, err
	}

	src, err := renderWire(proj, feats, steps, externals, uses, usesExt)
	if err != nil {
		return nil, err
	}
	p.generated(mainRel+"/wire_gen.go", src)

	var routes []routeEntry
	for _, f := range feats {
		if len(f.Routes) == 0 {
			continue
		}
		rsrc, err := renderRoutes(f, uses[f])
		if err != nil {
			return nil, err
		}
		p.generated(f.Dir+"/routes_gen.go", rsrc)
		for _, r := range f.Routes {
			routes = append(routes, routeEntry{feature: f, spec: r})
		}
	}
	if len(routes) > 0 {
		spec, err := renderOpenAPI(proj.Name, routes)
		if err != nil {
			return nil, err
		}
		p.generated(proj.Rel+"/api/openapi.json", spec)
	}
	p.Notes = append(p.Notes, fmt.Sprintf("wired %d constructor(s) across %d module(s) and %d route(s)", len(steps), len(feats), len(routes)))
	return p, nil
}

func uniqueVar(base string, used map[string]bool) string {
	v := base
	for i := 2; used[v]; i++ {
		v = base + strconv.Itoa(i)
	}
	used[v] = true
	return v
}

func fieldName(pkg, typeName string) string {
	pp := Pascal(pkg)
	if strings.HasPrefix(typeName, pp) {
		return typeName
	}
	return pp + typeName
}

// inferModules renders module_gen.go and new_gen.go for every feature
// without a hand-written ModuleDef (ADR 0007), adds them to the plan, and
// swaps them into the parsed packages, so that parseFeature reads inferred
// and hand-written modules alike. Stale generated files of packages that
// are not inferred are removed.
// writeProps writes the props.gen.ts types of .ts templates (ADR 0008) and
// removes those no longer needed.
func writeProps(proj *workspace.Project, pkgs map[string]*parsedPkg, p *Plan) error {
	var list []*modinfer.Package
	for _, ip := range sortedKeys(pkgs) {
		pk := pkgs[ip]
		rel := strings.TrimPrefix(strings.TrimPrefix(pk.dir, proj.Rel), "/")
		if rel == "" {
			rel = "."
		}
		list = append(list, &modinfer.Package{ImportPath: ip, Rel: rel, Name: pk.name, Files: pk.fileByName, Fset: pk.fset})
	}
	want, err := propsgen.Generate(proj.Dir, proj.GoModule, list)
	if err != nil {
		return fmt.Errorf("g wire: %w", err)
	}
	for _, rel := range sortedKeys(want) {
		p.generated(path.Join(proj.Rel, rel), want[rel])
	}
	existing, err := propsgen.Existing(proj.Dir)
	if err != nil {
		return err
	}
	for _, rel := range existing {
		if _, ok := want[rel]; !ok {
			p.remove(path.Join(proj.Rel, rel))
		}
	}
	return nil
}

func inferModules(proj *workspace.Project, pkgs map[string]*parsedPkg, p *Plan, explain bool) error {
	var list []*modinfer.Package
	for _, ip := range sortedKeys(pkgs) {
		pk := pkgs[ip]
		rel := strings.TrimPrefix(strings.TrimPrefix(pk.dir, proj.Rel), "/")
		if rel == "" {
			rel = "."
		}
		list = append(list, &modinfer.Package{ImportPath: ip, Rel: rel, Name: pk.name, Files: pk.fileByName, Fset: pk.fset})
	}
	mods, err := modinfer.Infer(list)
	if err != nil {
		return fmt.Errorf("g wire: %w", err)
	}
	for _, ip := range sortedKeys(pkgs) {
		pk := pkgs[ip]
		m := mods[ip]
		var replace []*ast.File
		if m != nil {
			msrc, err := modinfer.RenderModule(m)
			if err != nil {
				return fmt.Errorf("%s/%s: %w", pk.dir, modinfer.ModuleFile, err)
			}
			csrc, err := modinfer.RenderConstructors(m)
			if err != nil {
				return fmt.Errorf("%s/%s: %w", pk.dir, modinfer.CtorFile, err)
			}
			for _, g := range []struct {
				name string
				src  []byte
			}{{modinfer.ModuleFile, msrc}, {modinfer.CtorFile, csrc}} {
				rel := pk.dir + "/" + g.name
				if g.src == nil {
					if pk.fileByName[g.name] != nil {
						p.remove(rel)
					}
					continue
				}
				p.generated(rel, g.src)
				f, err := parser.ParseFile(pk.fset, rel, g.src, parser.ParseComments|parser.SkipObjectResolution)
				if err != nil {
					return fmt.Errorf("%s: %w", rel, err)
				}
				replace = append(replace, f)
			}
			p.Notes = append(p.Notes, m.Warnings...)
			if explain {
				for _, r := range m.Reasons {
					p.Notes = append(p.Notes, fmt.Sprintf("%s: %s", pk.dir, r))
				}
			}
		} else {
			for _, name := range []string{modinfer.ModuleFile, modinfer.CtorFile} {
				if pk.fileByName[name] != nil {
					p.remove(pk.dir + "/" + name)
				}
			}
		}
		// Drop on-disk generated files; keep the fresh ones.
		var files []*ast.File
		for name := range pk.fileByName {
			if modinfer.Generated(name) {
				delete(pk.fileByName, name)
			}
		}
		for _, f := range pk.files {
			if !modinfer.Generated(path.Base(pk.fset.Position(f.Package).Filename)) {
				files = append(files, f)
			}
		}
		for _, f := range replace {
			files = append(files, f)
			pk.fileByName[path.Base(pk.fset.Position(f.Package).Filename)] = f
		}
		pk.files = files
	}
	return nil
}

// parseProject parses every non-test package of a project.
func parseProject(root string, proj *workspace.Project) (map[string]*parsedPkg, error) {
	fset := token.NewFileSet()
	pkgs := map[string]*parsedPkg{}
	err := filepath.WalkDir(proj.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			n := d.Name()
			if p != proj.Dir && (n == "testdata" || n == "vendor" || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		dir := filepath.Dir(p)
		rel, _ := filepath.Rel(proj.Dir, dir)
		ip := proj.GoModule
		if rel != "." {
			ip += "/" + filepath.ToSlash(rel)
		}
		pk := pkgs[ip]
		if pk == nil {
			wrel, _ := filepath.Rel(root, dir)
			pk = &parsedPkg{importPath: ip, dir: filepath.ToSlash(wrel), name: f.Name.Name, fileByName: map[string]*ast.File{}, fset: fset}
			pkgs[ip] = pk
		}
		pk.files = append(pk.files, f)
		pk.fileByName[filepath.Base(p)] = f
		return nil
	})
	return pkgs, err
}

type externalField struct {
	Name string
	Type typeRef
}

func findExternals(pk *parsedPkg) ([]externalField, error) {
	for _, f := range pk.files {
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, s := range gd.Specs {
				ts, ok := s.(*ast.TypeSpec)
				if !ok || ts.Name.Name != "Externals" {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					return nil, errors.New("Externals must be a struct")
				}
				var out []externalField
				for _, fld := range st.Fields.List {
					t, err := typeOf(fld.Type, f, pk.importPath)
					if err != nil {
						return nil, fmt.Errorf("Externals: %w", err)
					}
					for _, n := range fld.Names {
						out = append(out, externalField{Name: n.Name, Type: t})
					}
				}
				return out, nil
			}
		}
	}
	return nil, fmt.Errorf("%s: no `type Externals struct` found in package main; declare it to list the values the composition root supplies", pk.dir)
}

var predeclared = map[string]bool{"string": true, "bool": true, "int": true, "int64": true, "int32": true,
	"uint": true, "uint64": true, "float64": true, "byte": true, "rune": true, "error": true, "any": true}

func typeOf(e ast.Expr, f *ast.File, pkgPath string) (typeRef, error) {
	switch t := e.(type) {
	case *ast.StarExpr:
		r, err := typeOf(t.X, f, pkgPath)
		if err != nil {
			return r, err
		}
		if r.Ptr {
			return r, errors.New("pointer-to-pointer types are not supported")
		}
		r.Ptr = true
		return r, nil
	case *ast.Ident:
		if predeclared[t.Name] {
			return typeRef{Name: t.Name}, nil
		}
		return typeRef{Path: pkgPath, Name: t.Name}, nil
	case *ast.SelectorExpr:
		x, ok := t.X.(*ast.Ident)
		if !ok {
			break
		}
		for _, s := range f.Imports {
			p, _ := strconv.Unquote(s.Path.Value)
			name := path.Base(p)
			if s.Name != nil {
				name = s.Name.Name
			}
			if name == x.Name {
				return typeRef{Path: p, Name: t.Sel.Name}, nil
			}
		}
		return typeRef{}, fmt.Errorf("unknown package %q", x.Name)
	}
	var b bytes.Buffer
	_ = format.Node(&b, token.NewFileSet(), e)
	return typeRef{}, fmt.Errorf("unsupported type %s (use a named type)", b.String())
}

func parseFeature(root string, pk *parsedPkg) (*wireFeature, error) {
	var lit *ast.CompositeLit
	var litFile *ast.File
	for _, f := range pk.files {
		ast.Inspect(f, func(n ast.Node) bool {
			if cl, ok := n.(*ast.CompositeLit); ok && lit == nil {
				if sel, ok := cl.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "ModuleDef" {
					lit, litFile = cl, f
				}
			}
			return lit == nil
		})
	}
	if lit == nil {
		return nil, nil
	}
	funcs := map[string]*ast.FuncDecl{}
	fileOf := map[string]*ast.File{}
	for _, f := range pk.files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
				funcs[fd.Name.Name] = fd
				fileOf[fd.Name.Name] = f
			}
		}
	}
	feat := &wireFeature{ImportPath: pk.importPath, Dir: pk.dir, Pkg: pk.name, Exports: map[string]bool{}, Files: pk.fileByName}
	mkCtor := func(ident string, isCtl bool) (*ctor, error) {
		fd, ok := funcs[ident]
		if !ok {
			return nil, fmt.Errorf("%s: constructor %s is listed in ModuleDef but not declared in package %s", pk.dir, ident, pk.name)
		}
		if !ast.IsExported(ident) {
			return nil, fmt.Errorf("%s: constructor %s must be exported so the composition root can call it", pk.dir, ident)
		}
		c := &ctor{Ident: ident, Feature: feat, IsCtl: isCtl}
		f := fileOf[ident]
		for _, prm := range fd.Type.Params.List {
			if _, ok := prm.Type.(*ast.Ellipsis); ok {
				return nil, fmt.Errorf("%s.%s: variadic constructors are not supported", pk.name, ident)
			}
			t, err := typeOf(prm.Type, f, pk.importPath)
			if err != nil {
				return nil, fmt.Errorf("%s.%s: %w", pk.name, ident, err)
			}
			n := len(prm.Names)
			if n == 0 {
				n = 1
			}
			for i := 0; i < n; i++ {
				c.Params = append(c.Params, t)
			}
		}
		res := fd.Type.Results
		if res == nil || res.NumFields() == 0 || res.NumFields() > 2 {
			return nil, fmt.Errorf("%s.%s must return T or (T, error)", pk.name, ident)
		}
		t, err := typeOf(res.List[0].Type, f, pk.importPath)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", pk.name, ident, err)
		}
		c.Result = t
		if res.NumFields() == 2 {
			last := res.List[len(res.List)-1]
			if id, ok := last.Type.(*ast.Ident); !ok || id.Name != "error" {
				return nil, fmt.Errorf("%s.%s: second result must be error", pk.name, ident)
			}
			c.HasErr = true
		}
		return c, nil
	}
	idents := func(e ast.Expr) []ast.Expr {
		if cl, ok := e.(*ast.CompositeLit); ok {
			return cl.Elts
		}
		return nil
	}
	var exportIdents []string
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key := kv.Key.(*ast.Ident).Name
		for _, e := range idents(kv.Value) {
			switch key {
			case "Name":
			case "Providers", "Controllers":
				id, ok := e.(*ast.Ident)
				if !ok {
					return nil, fmt.Errorf("%s: %s entries must be constructor identifiers declared in the package", pk.dir, key)
				}
				c, err := mkCtor(id.Name, key == "Controllers")
				if err != nil {
					return nil, err
				}
				if c.IsCtl {
					feat.Controls = append(feat.Controls, c)
				} else {
					feat.Providers = append(feat.Providers, c)
				}
			case "Exports":
				if id, ok := e.(*ast.Ident); ok {
					exportIdents = append(exportIdents, id.Name)
				}
			case "Imports":
				if call, ok := e.(*ast.CallExpr); ok {
					e = call.Fun
				}
				if sel, ok := e.(*ast.SelectorExpr); ok {
					if t, err := typeOf(sel, litFile, pk.importPath); err == nil {
						feat.Imports = append(feat.Imports, t.Path)
					}
				}
			}
		}
		if key == "Name" {
			if bl, ok := kv.Value.(*ast.BasicLit); ok {
				feat.ModName, _ = strconv.Unquote(bl.Value)
			}
		}
	}
	for _, e := range exportIdents {
		for _, c := range feat.Providers {
			if c.Ident == e {
				feat.Exports[c.Result.key()] = true
			}
		}
	}
	feat.HasViews = declaresViewSet(pk)
	specs, err := routing.ParseDir(filepath.Join(root, filepath.FromSlash(pk.dir)))
	if err != nil {
		return nil, err
	}
	feat.Routes = specs
	return feat, nil
}

// declaresViewSet reports whether the package declares a package-level
// `var Views = mvc.ViewSet{...}`.
func declaresViewSet(pk *parsedPkg) bool {
	for _, f := range pk.files {
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, s := range gd.Specs {
				vs := s.(*ast.ValueSpec)
				for i, n := range vs.Names {
					if n.Name != "Views" || i >= len(vs.Values) {
						continue
					}
					cl, ok := vs.Values[i].(*ast.CompositeLit)
					if !ok {
						continue
					}
					if t, err := typeOf(cl.Type, f, pk.importPath); err == nil && t.Path == mvcImport && t.Name == "ViewSet" && !t.Ptr {
						return true
					}
				}
			}
		}
	}
	return false
}

func featureOrder(feats []*wireFeature, byPath map[string]*wireFeature) ([]*wireFeature, error) {
	state := map[string]int{}
	var order []*wireFeature
	var stack []string
	var visit func(f *wireFeature) error
	visit = func(f *wireFeature) error {
		switch state[f.ImportPath] {
		case 2:
			return nil
		case 1:
			return fmt.Errorf("g wire: module import cycle: %s -> %s", strings.Join(stack, " -> "), f.ModName)
		}
		state[f.ImportPath] = 1
		stack = append(stack, f.ModName)
		for _, ip := range f.Imports {
			dep, ok := byPath[ip]
			if !ok {
				continue // module outside this project (e.g. a library); its providers must come via Externals
			}
			if err := visit(dep); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		state[f.ImportPath] = 2
		order = append(order, f)
		return nil
	}
	for _, f := range feats {
		if err := visit(f); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// --- rendering ---------------------------------------------------------------

type importSet struct {
	byPath map[string]string
	used   map[string]bool
}

func newImports() *importSet {
	return &importSet{byPath: map[string]string{}, used: map[string]bool{"main": true, "fmt": true, "errors": true, "routing": true}}
}

func (s *importSet) alias(p string) string {
	if a, ok := s.byPath[p]; ok {
		return a
	}
	base := PkgName(path.Base(p))
	a := base
	for i := 2; s.used[a]; i++ {
		a = base + strconv.Itoa(i)
	}
	s.used[a] = true
	s.byPath[p] = a
	return a
}

func (s *importSet) typ(t typeRef) string {
	n := t.Name
	if t.Path != "" {
		n = s.alias(t.Path) + "." + n
	}
	if t.Ptr {
		n = "*" + n
	}
	return n
}

func renderWire(proj *workspace.Project, feats []*wireFeature, steps []*ctor, ext []externalField, uses map[*wireFeature]map[string]*controllerUses, usesExt bool) ([]byte, error) {
	imps := newImports()
	var body bytes.Buffer
	needFmt := false
	exprOf := map[string]string{}
	for _, e := range ext {
		exprOf[e.Type.key()] = "ext." + e.Name
	}
	// Visible-by-feature resolution is already validated; for code generation
	// each parameter resolves to the variable of the nearest provider.
	vis := map[*wireFeature]map[string]string{}
	exportVars := map[string]map[string]string{}
	for _, c := range steps {
		f := c.Feature
		if vis[f] == nil {
			vis[f] = map[string]string{}
			for k, v := range exprOf {
				vis[f][k] = v
			}
			for _, ip := range f.Imports {
				for k, v := range exportVars[ip] {
					vis[f][k] = v
				}
			}
		}
		var args []string
		for _, prm := range c.Params {
			args = append(args, vis[f][prm.key()])
		}
		call := fmt.Sprintf("%s.%s(%s)", imps.alias(f.ImportPath), c.Ident, strings.Join(args, ", "))
		if c.HasErr {
			needFmt = true
			fmt.Fprintf(&body, "\t%s, err := %s\n\tif err != nil {\n\t\treturn nil, fmt.Errorf(\"%s.%s: %%w\", err)\n\t}\n", c.Var, call, f.Pkg, c.Ident)
		} else {
			fmt.Fprintf(&body, "\t%s := %s\n", c.Var, call)
		}
		fmt.Fprintf(&body, "\tc.%s = %s\n", c.Field, c.Var)
		if !c.IsCtl {
			vis[f][c.Result.key()] = c.Var
			if f.Exports[c.Result.key()] {
				if exportVars[f.ImportPath] == nil {
					exportVars[f.ImportPath] = map[string]string{}
				}
				exportVars[f.ImportPath][c.Result.key()] = c.Var
			}
		}
	}
	if len(steps) == 0 {
		body.WriteString("\t_ = ext\n")
	}

	// Fail clearly, before any constructor runs, when an external that a
	// constructor needs was left nil (e.g. no database configured).
	neededBy := map[string][]string{}
	for _, c := range steps {
		for _, prm := range c.Params {
			call := c.Feature.Pkg + "." + c.Ident
			if l := neededBy[prm.key()]; len(l) == 0 || l[len(l)-1] != call {
				neededBy[prm.key()] = append(l, call)
			}
		}
	}
	var checks bytes.Buffer
	for _, e := range ext {
		users := neededBy[e.Type.key()]
		if len(users) == 0 || e.Type.Path == "" {
			continue // unused, or a predeclared type that cannot be nil
		}
		cond := "any(ext." + e.Name + ") == nil" // interfaces; always false for struct values
		if e.Type.Ptr {
			cond = "ext." + e.Name + " == nil"
		}
		typ := path.Base(e.Type.Path) + "." + e.Type.Name // for the message only: no import
		if e.Type.Ptr {
			typ = "*" + typ
		}
		msg := fmt.Sprintf("Externals.%s (%s) is nil; it is needed by %s", e.Name, typ, strings.Join(users, ", "))
		fmt.Fprintf(&checks, "\tif %s {\n\t\treturn nil, errors.New(%q)\n\t}\n", cond, msg)
	}

	// View sets: emitted for web apps (an *mvc.Views external) and for any
	// app whose features declare views.
	var viewSets []string
	for _, f := range feats {
		if f.HasViews {
			viewSets = append(viewSets, imps.alias(f.ImportPath)+".Views")
		}
	}
	emitViews := len(viewSets) > 0
	for _, e := range ext {
		if e.Type.Path == mvcImport && e.Type.Name == "Views" {
			emitViews = true
		}
	}
	if emitViews {
		imps.alias(mvcImport)
	}

	var fields bytes.Buffer
	for _, c := range steps {
		fmt.Fprintf(&fields, "\t%s %s\n", c.Field, imps.typ(c.Result))
	}
	if usesExt {
		fields.WriteString("\n\t// ext is kept for the //go:use middleware that RegisterRoutes takes from Externals.\n\text Externals\n")
	}

	var routes bytes.Buffer
	for _, f := range feats {
		for _, recv := range routeReceivers(f) {
			for _, c := range f.Controls {
				if c.Result.Name == recv && c.Result.Path == f.ImportPath {
					args := "c." + c.Field
					if cu := uses[f][recv]; cu != nil {
						for _, prm := range cu.Params {
							args += ", " + prm.Expr
						}
					}
					fmt.Fprintf(&routes, "\tif err := %s.Register%sRoutes(r, %s); err != nil {\n\t\treturn err\n\t}\n", imps.alias(f.ImportPath), recv, args)
				}
			}
		}
	}
	if routes.Len() == 0 {
		routes.WriteString("\t_ = r\n")
	}

	var out bytes.Buffer
	out.WriteString("// Code generated by garmi g wire. DO NOT EDIT.\n\npackage main\n\nimport (\n")
	if needFmt || checks.Len() > 0 {
		if checks.Len() > 0 {
			out.WriteString("\t\"errors\"\n")
		}
		if needFmt {
			out.WriteString("\t\"fmt\"\n")
		}
		out.WriteString("\n")
	}
	out.WriteString("\t\"github.com/fessalonline/garmi/pkg/routing\"\n")
	paths := make([]string, 0, len(imps.byPath))
	for p := range imps.byPath {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		a := imps.byPath[p]
		if a == path.Base(p) {
			fmt.Fprintf(&out, "\t%q\n", p)
		} else {
			fmt.Fprintf(&out, "\t%s %q\n", a, p)
		}
	}
	out.WriteString(")\n\n")
	out.WriteString("// Container holds every provider and controller built by Build.\ntype Container struct {\n")
	out.Write(fields.Bytes())
	out.WriteString("}\n\n")
	fmt.Fprintf(&out, "// Build calls every constructor of the %s app explicitly, in dependency\n// order. A missing or mistyped dependency is a compile error.\n", proj.Name)
	out.WriteString("func Build(ext Externals) (*Container, error) {\n")
	out.Write(checks.Bytes())
	out.WriteString("\tc := &Container{}\n")
	if usesExt {
		out.WriteString("\tc.ext = ext\n")
	}
	out.Write(body.Bytes())
	out.WriteString("\treturn c, nil\n}\n\n")
	out.WriteString("// RegisterRoutes registers the //go:route methods of every controller.\nfunc (c *Container) RegisterRoutes(r *routing.Router) error {\n")
	out.Write(routes.Bytes())
	out.WriteString("\treturn nil\n}\n")
	if emitViews {
		fmt.Fprintf(&out, "\n// ViewSets lists the view variables every feature declares (its exported\n// Views); pass it to mvc.Load as Options.ViewSets.\nfunc ViewSets() []%s.ViewSet {\n\treturn []%s.ViewSet{", imps.alias(mvcImport), imps.alias(mvcImport))
		if len(viewSets) > 0 {
			out.WriteString("\n\t\t" + strings.Join(viewSets, ",\n\t\t") + ",\n\t")
		}
		out.WriteString("}\n}\n")
	}
	src, err := format.Source(out.Bytes())
	if err != nil {
		return nil, fmt.Errorf("formatting wire_gen.go: %w\n%s", err, out.String())
	}
	return src, nil
}

func routeReceivers(f *wireFeature) []string {
	var out []string
	for _, r := range f.Routes {
		out = append(out, r.Receiver)
	}
	return sortedUnique(out)
}

func renderRoutes(f *wireFeature, uses map[string]*controllerUses) ([]byte, error) {
	imps := &importSet{byPath: map[string]string{}, used: map[string]bool{f.Pkg: true, "routing": true}}
	var body bytes.Buffer
	for _, recv := range routeReceivers(f) {
		cu := uses[recv]
		params := ""
		if cu != nil {
			for _, prm := range cu.Params {
				t := prm.Type
				typ := t.Name
				if t.Path != f.ImportPath && t.Path != "" {
					typ = imps.alias(t.Path) + "." + t.Name
				}
				if t.Ptr {
					typ = "*" + typ
				}
				params += ", " + prm.Param + " " + typ
			}
		}
		fmt.Fprintf(&body, "\n// Register%sRoutes registers the //go:route methods of %s.\nfunc Register%sRoutes(r *routing.Router, c *%s%s) error {\n", recv, recv, recv, recv, params)
		for _, rt := range f.Routes {
			if rt.Receiver != recv {
				continue
			}
			router := "r"
			if cu != nil && len(cu.Routes[rt.Method]) > 0 {
				var wraps []string
				for _, p := range cu.Routes[rt.Method] {
					wraps = append(wraps, p+".Wrap")
				}
				router = fmt.Sprintf("r.Group(\"\", %s)", strings.Join(wraps, ", "))
			}
			fmt.Fprintf(&body, "\tif err := %s.HandleFunc(%q, %q, c.%s); err != nil {\n\t\treturn err\n\t}\n", router, rt.HTTPMethod, rt.Path, rt.Method)
		}
		body.WriteString("\treturn nil\n}\n")
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by garmi g wire from //go:route tags. DO NOT EDIT.\n\npackage %s\n\n", f.Pkg)
	if len(imps.byPath) == 0 {
		b.WriteString("import \"github.com/fessalonline/garmi/pkg/routing\"\n")
	} else {
		b.WriteString("import (\n\t\"github.com/fessalonline/garmi/pkg/routing\"\n")
		for _, p := range sortedKeys(imps.byPath) {
			if a := imps.byPath[p]; a == path.Base(p) {
				fmt.Fprintf(&b, "\t%q\n", p)
			} else {
				fmt.Fprintf(&b, "\t%s %q\n", a, p)
			}
		}
		b.WriteString(")\n")
	}
	b.Write(body.Bytes())
	return format.Source(b.Bytes())
}

// resolveUses resolves every //go:use entry of every controller against what
// its module can see (own providers, exports of imported modules,
// Externals), like a constructor parameter. It returns, per feature and
// controller, the middleware parameters of the generated Register…Routes,
// and whether any entry resolved to an external.
func resolveUses(root string, pkgs map[string]*parsedPkg, feats []*wireFeature, visible map[*wireFeature]map[string]string, steps []*ctor) (map[*wireFeature]map[string]*controllerUses, bool, error) {
	exprOf := map[string]string{} // wire_gen variable -> expression inside a Container method
	for _, c := range steps {
		exprOf[c.Var] = "c." + c.Field
	}
	wraps := wrapMethods(pkgs)
	out := map[*wireFeature]map[string]*controllerUses{}
	usesExt := false
	var errs []string
	for _, f := range feats {
		for _, rt := range f.Routes {
			for _, u := range rt.Use {
				pos := u.Pos.String()
				if rel, err := filepath.Rel(root, u.Pos.Filename); err == nil {
					pos = fmt.Sprintf("%s:%d:%d", filepath.ToSlash(rel), u.Pos.Line, u.Pos.Column)
				}
				t := typeRef{Path: f.ImportPath, Name: u.Name}
				if pkg, name, ok := strings.Cut(u.Name, "."); ok {
					var err error
					if t, err = qualifiedUse(pkg, name, f, visible[f], pkgs); err != nil {
						errs = append(errs, fmt.Sprintf("%s: //go:use %s: %v", pos, u.Name, err))
						continue
					}
				}
				var expr string
				for _, ptr := range []bool{true, false} {
					t.Ptr = ptr
					if v, ok := visible[f][t.key()]; ok {
						if strings.HasPrefix(v, "ext.") {
							expr, usesExt = "c."+v, true
						} else {
							expr = exprOf[v]
						}
						break
					}
				}
				if expr == "" {
					t.Ptr = true
					errs = append(errs, fmt.Sprintf("%s: //go:use %s: no provider of %s or %s is visible in module %q (its own providers, the Exports of the modules it imports, or Externals)",
						pos, u.Name, t.key(), strings.TrimPrefix(t.key(), "*"), f.ModName))
					continue
				}
				if has, declared := wraps[typeRef{Path: t.Path, Name: t.Name}.key()]; declared && !has {
					errs = append(errs, fmt.Sprintf("%s: //go:use %s: %s has no Wrap(http.Handler) http.Handler method", pos, u.Name, u.Name))
					continue
				}
				if out[f] == nil {
					out[f] = map[string]*controllerUses{}
				}
				cu := out[f][rt.Receiver]
				if cu == nil {
					cu = &controllerUses{Routes: map[string][]string{}}
					out[f][rt.Receiver] = cu
				}
				param := ""
				for _, prm := range cu.Params {
					if prm.Type == t {
						param = prm.Param
					}
				}
				if param == "" {
					used := map[string]bool{"r": true, "c": true, "err": true, f.Pkg: true, "routing": true}
					for _, prm := range cu.Params {
						used[prm.Param] = true
					}
					base := Camel(t.Name)
					if t.Path != f.ImportPath {
						base = Camel(path.Base(t.Path)) + Pascal(t.Name)
					}
					param = uniqueVar(base, used)
					cu.Params = append(cu.Params, useParam{Type: t, Param: param, Expr: expr})
				}
				cu.Routes[rt.Method] = append(cu.Routes[rt.Method], param)
			}
		}
	}
	if len(errs) > 0 {
		return nil, false, fmt.Errorf("g wire: cannot resolve //go:use middleware:\n  %s", strings.Join(errs, "\n  "))
	}
	return out, usesExt, nil
}

// qualifiedUse resolves "pkg.Name" in a //go:use entry. The directive's file
// need not import pkg (that would be an unused import): pkg is matched
// against the package names of the types the module can see. An import in
// the file, when there is one, settles ambiguity.
func qualifiedUse(pkg, name string, f *wireFeature, visible map[string]string, pkgs map[string]*parsedPkg) (typeRef, error) {
	pkgName := func(p string) string {
		if pk := pkgs[p]; pk != nil {
			return pk.name
		}
		return PkgName(path.Base(p))
	}
	var paths []string
	for key := range visible {
		k := strings.TrimPrefix(key, "*")
		i := strings.LastIndex(k, ".")
		if i < 0 || k[i+1:] != name {
			continue
		}
		if p := k[:i]; pkgName(p) == pkg && !slices.Contains(paths, p) {
			paths = append(paths, p)
		}
	}
	switch len(paths) {
	case 1:
		return typeRef{Path: paths[0], Name: name}, nil
	case 0:
		return typeRef{}, fmt.Errorf("no type %s.%s is visible in module %q (its own providers, the Exports of the modules it imports, or Externals)", pkg, name, f.ModName)
	}
	for _, file := range f.Files {
		if t, err := typeOf(&ast.SelectorExpr{X: ast.NewIdent(pkg), Sel: ast.NewIdent(name)}, file, f.ImportPath); err == nil && slices.Contains(paths, t.Path) {
			return t, nil
		}
	}
	sort.Strings(paths)
	return typeRef{}, fmt.Errorf("%s.%s is ambiguous (%s)", pkg, name, strings.Join(paths, ", "))
}

// wrapMethods reports, for every named type declared in the project (key
// path.Name), whether it has a Wrap method: a method on the type or its
// pointer, or a method of an interface type.
func wrapMethods(pkgs map[string]*parsedPkg) map[string]bool {
	out := map[string]bool{}
	for _, pk := range pkgs {
		for _, f := range pk.files {
			for _, decl := range f.Decls {
				switch d := decl.(type) {
				case *ast.GenDecl:
					for _, sp := range d.Specs {
						ts, ok := sp.(*ast.TypeSpec)
						if !ok {
							continue
						}
						key := typeRef{Path: pk.importPath, Name: ts.Name.Name}.key()
						if _, seen := out[key]; !seen {
							out[key] = false
						}
						if it, ok := ts.Type.(*ast.InterfaceType); ok {
							for _, m := range it.Methods.List {
								for _, n := range m.Names {
									if n.Name == "Wrap" {
										out[key] = true
									}
								}
							}
						}
					}
				case *ast.FuncDecl:
					if d.Recv != nil && len(d.Recv.List) > 0 && d.Name.Name == "Wrap" {
						if recv := receiverTypeName(d.Recv.List[0].Type); recv != "" {
							out[typeRef{Path: pk.importPath, Name: recv}.key()] = true
						}
					}
				}
			}
		}
	}
	return out
}

func receiverTypeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return receiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return receiverTypeName(t.X)
	case *ast.IndexListExpr:
		return receiverTypeName(t.X)
	}
	return ""
}

type routeEntry struct {
	feature *wireFeature
	spec    routing.RouteSpec
}

func renderOpenAPI(title string, routes []routeEntry) ([]byte, error) {
	type param struct {
		Name     string            `json:"name"`
		In       string            `json:"in"`
		Required bool              `json:"required"`
		Schema   map[string]string `json:"schema"`
	}
	type op struct {
		OperationID string                       `json:"operationId"`
		Tags        []string                     `json:"tags"`
		Parameters  []param                      `json:"parameters,omitempty"`
		Responses   map[string]map[string]string `json:"responses"`
	}
	paths := map[string]map[string]op{}
	for _, r := range routes {
		p := r.spec.Path
		for _, prm := range r.spec.Params {
			p = strings.Replace(p, ":"+prm, "{"+prm+"}", 1)
		}
		if paths[p] == nil {
			paths[p] = map[string]op{}
		}
		o := op{OperationID: r.spec.Receiver + "." + r.spec.Method, Tags: []string{r.feature.ModName},
			Responses: map[string]map[string]string{"default": {"description": "response"}}}
		for _, prm := range r.spec.Params {
			o.Parameters = append(o.Parameters, param{Name: prm, In: "path", Required: true, Schema: map[string]string{"type": "string"}})
		}
		paths[p][strings.ToLower(r.spec.HTTPMethod)] = o
	}
	doc := map[string]any{
		"openapi": "3.1.0",
		"info":    map[string]string{"title": title, "version": "0.0.0", "x-generated-by": GeneratedMarker},
		"paths":   paths,
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	return append(b, '\n'), err
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
