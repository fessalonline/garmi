// Package lint implements `garmi lint boundaries`: a static analyzer that
// enforces module boundaries declared with modkit.ModuleDef.
//
// A "feature" is a package that declares a modkit.ModuleDef at package level.
// Rules:
//
//   - exports:  outside a feature, only symbols the feature exports may be
//     used: the module itself, the identifiers listed in Exports, the types
//     those constructors return, and the types appearing in those types'
//     method signatures (the API the export exposes).
//   - impl:     packages below a feature's directory are its implementation;
//     only the feature itself may import them.
//   - imports:  a feature that uses another feature must list that module in
//     its ModuleDef.Imports.
//   - platform: packages under pkg/platform must not import any feature.
//
// The composition root (package main) wires providers and may use any symbol
// of a feature's root package; test files are not checked.
package lint

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/fessalonline/garmi/internal/workspace"
)

// ModkitPath is the import path of the module system package.
const ModkitPath = "github.com/fessalonline/garmi/pkg/modkit"

// Rule identifiers.
const (
	RuleExports  = "exports"
	RuleImpl     = "impl"
	RuleImports  = "imports"
	RulePlatform = "platform"
)

// Violation is one boundary problem.
type Violation struct {
	Rule    string
	Pos     token.Position // Filename is relative to the workspace root
	Message string
	Hint    string
}

func (v Violation) String() string {
	s := fmt.Sprintf("%s: [%s] %s", v.Pos, v.Rule, v.Message)
	if v.Hint != "" {
		s += "\n    hint: " + v.Hint
	}
	return s
}

// Report is the result of Lint.
type Report struct {
	Packages   int
	Features   []string // feature import paths, sorted
	Violations []Violation
}

// Err returns an error summarizing violations, or nil.
func (r *Report) Err() error {
	if len(r.Violations) == 0 {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d boundary violation(s):", len(r.Violations))
	for _, v := range r.Violations {
		b.WriteString("\n" + v.String())
	}
	return errors.New(b.String())
}

type feature struct {
	modName  string // ModuleDef.Name
	symbol   string // package-level identifier holding/returning the ModuleDef
	exports  []string
	imports  []string // import paths of features listed in Imports
	exported map[string]bool
	pos      token.Position
}

type pkg struct {
	importPath string
	dir        string // absolute
	rel        string // workspace-relative, slash
	name       string
	files      []*ast.File
	feature    *feature
}

type analyzer struct {
	root  string
	fset  *token.FileSet
	pkgs  map[string]*pkg // by import path
	feats []*pkg
}

// Lint analyzes every Go project in the workspace.
func Lint(ws *workspace.Workspace) (*Report, error) {
	a := &analyzer{root: ws.Root, fset: token.NewFileSet(), pkgs: map[string]*pkg{}}
	for _, p := range ws.Projects {
		if p.GoModule == "" {
			continue
		}
		if err := a.load(p); err != nil {
			return nil, err
		}
	}
	for _, p := range a.sortedPkgs() {
		if f := a.findFeature(p); f != nil {
			p.feature = f
			a.feats = append(a.feats, p)
		}
	}
	for _, fp := range a.feats {
		a.computeExported(fp)
	}
	rep := &Report{Packages: len(a.pkgs)}
	for _, fp := range a.feats {
		rep.Features = append(rep.Features, fp.importPath)
	}
	for _, p := range a.sortedPkgs() {
		rep.Violations = append(rep.Violations, a.check(p)...)
	}
	sort.SliceStable(rep.Violations, func(i, j int) bool {
		pi, pj := rep.Violations[i].Pos, rep.Violations[j].Pos
		if pi.Filename != pj.Filename {
			return pi.Filename < pj.Filename
		}
		return pi.Offset < pj.Offset
	})
	return rep, nil
}

func (a *analyzer) sortedPkgs() []*pkg {
	out := make([]*pkg, 0, len(a.pkgs))
	for _, p := range a.pkgs {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].importPath < out[j].importPath })
	return out
}

// load parses every non-test Go file of a project's module.
func (a *analyzer) load(p *workspace.Project) error {
	return filepath.WalkDir(p.Dir, func(fpath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if fpath != p.Dir && (name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			if fpath != p.Dir {
				if _, err := os.Stat(filepath.Join(fpath, "go.mod")); err == nil {
					return filepath.SkipDir // nested module
				}
			}
			return nil
		}
		if !strings.HasSuffix(fpath, ".go") || strings.HasSuffix(fpath, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(a.fset, fpath, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		if !buildable(f) {
			return nil
		}
		dir := filepath.Dir(fpath)
		relToProject, _ := filepath.Rel(p.Dir, dir)
		ip := p.GoModule
		if relToProject != "." {
			ip += "/" + filepath.ToSlash(relToProject)
		}
		pk := a.pkgs[ip]
		if pk == nil {
			rel, _ := filepath.Rel(a.root, dir)
			pk = &pkg{importPath: ip, dir: dir, rel: filepath.ToSlash(rel), name: f.Name.Name}
			a.pkgs[ip] = pk
		}
		pk.files = append(pk.files, f)
		return nil
	})
}

// buildable skips files excluded with a "//go:build ignore" constraint.
func buildable(f *ast.File) bool {
	for _, cg := range f.Comments {
		if cg.Pos() >= f.Package {
			break
		}
		for _, c := range cg.List {
			if strings.TrimSpace(c.Text) == "//go:build ignore" {
				return false
			}
		}
	}
	return true
}

func importName(spec *ast.ImportSpec) (path, name string) {
	path, _ = strconv.Unquote(spec.Path.Value)
	if spec.Name != nil {
		return path, spec.Name.Name
	}
	return path, pathBase(path)
}

// pathBase guesses a package name from its import path (last element, minus
// a major-version suffix).
func pathBase(p string) string {
	b := path.Base(p)
	if strings.HasPrefix(b, "v") && len(b) > 1 && strings.Trim(b[1:], "0123456789") == "" {
		b = path.Base(path.Dir(p))
	}
	return b
}

// aliasFor returns the local name of importPath in f, or "".
func aliasFor(f *ast.File, importPath string) string {
	for _, s := range f.Imports {
		if p, n := importName(s); p == importPath {
			return n
		}
	}
	return ""
}

// findFeature looks for a package-level ModuleDef literal.
func (a *analyzer) findFeature(p *pkg) *feature {
	for _, f := range p.files {
		mk := aliasFor(f, ModkitPath)
		if mk == "" || mk == "_" {
			continue
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, v := range vs.Values {
						if lit := moduleDefLit(v, mk); lit != nil && i < len(vs.Names) {
							return a.parseModuleDef(f, vs.Names[i].Name, lit)
						}
					}
				}
			case *ast.FuncDecl:
				if d.Recv != nil || d.Body == nil {
					continue
				}
				var found *ast.CompositeLit
				ast.Inspect(d.Body, func(n ast.Node) bool {
					if r, ok := n.(*ast.ReturnStmt); ok && found == nil {
						for _, res := range r.Results {
							if lit := moduleDefLit(res, mk); lit != nil {
								found = lit
							}
						}
					}
					return found == nil
				})
				if found != nil {
					return a.parseModuleDef(f, d.Name.Name, found)
				}
			}
		}
	}
	return nil
}

func moduleDefLit(e ast.Expr, modkitAlias string) *ast.CompositeLit {
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = u.X
	}
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	sel, ok := lit.Type.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "ModuleDef" {
		return nil
	}
	if id, ok := sel.X.(*ast.Ident); ok && id.Name == modkitAlias {
		return lit
	}
	return nil
}

func (a *analyzer) parseModuleDef(f *ast.File, symbol string, lit *ast.CompositeLit) *feature {
	ft := &feature{symbol: symbol, pos: a.pos(lit.Pos())}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, _ := kv.Key.(*ast.Ident)
		list, _ := kv.Value.(*ast.CompositeLit)
		if key == nil {
			continue
		}
		switch key.Name {
		case "Name":
			if bl, ok := kv.Value.(*ast.BasicLit); ok {
				ft.modName, _ = strconv.Unquote(bl.Value)
			}
		case "Exports":
			if list == nil {
				continue
			}
			for _, e := range list.Elts {
				if id, ok := e.(*ast.Ident); ok {
					ft.exports = append(ft.exports, id.Name)
				}
			}
		case "Imports":
			if list == nil {
				continue
			}
			for _, e := range list.Elts {
				if call, ok := e.(*ast.CallExpr); ok {
					e = call.Fun
				}
				if sel, ok := e.(*ast.SelectorExpr); ok {
					if x, ok := sel.X.(*ast.Ident); ok {
						for _, s := range f.Imports {
							if p, n := importName(s); n == x.Name {
								ft.imports = append(ft.imports, p)
							}
						}
					}
				}
			}
		}
	}
	return ft
}

// computeExported derives the symbols other packages may use.
func (a *analyzer) computeExported(p *pkg) {
	ft := p.feature
	ft.exported = map[string]bool{ft.symbol: true}
	funcs := map[string]*ast.FuncDecl{}
	types := map[string]*ast.TypeSpec{}
	methods := map[string][]*ast.FuncDecl{}
	for _, f := range p.files {
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					funcs[d.Name.Name] = d
				} else if len(d.Recv.List) > 0 {
					recv := baseTypeName(d.Recv.List[0].Type)
					methods[recv] = append(methods[recv], d)
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if ts, ok := s.(*ast.TypeSpec); ok {
						types[ts.Name.Name] = ts
					}
				}
			}
		}
	}
	local := func(e ast.Expr) []string {
		var out []string
		ast.Inspect(e, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				return false // another package's type
			case *ast.Ident:
				if _, ok := types[x.Name]; ok {
					out = append(out, x.Name)
				}
			}
			return true
		})
		return out
	}
	var exposedTypes []string
	for _, name := range ft.exports {
		ft.exported[name] = true
		if fn, ok := funcs[name]; ok {
			// Parameter and result types of an exported constructor are part
			// of the API it exposes.
			exposedTypes = append(exposedTypes, local(fn.Type)...)
		}
		if _, ok := types[name]; ok {
			exposedTypes = append(exposedTypes, name)
		}
	}
	// One level of API expansion: types in the exposed types' method
	// signatures (or interface methods).
	for _, tn := range exposedTypes {
		ft.exported[tn] = true
		var sigs []ast.Expr
		for _, m := range methods[tn] {
			if ast.IsExported(m.Name.Name) {
				sigs = append(sigs, m.Type)
			}
		}
		if it, ok := types[tn].Type.(*ast.InterfaceType); ok {
			for _, m := range it.Methods.List {
				sigs = append(sigs, m.Type)
			}
		}
		for _, s := range sigs {
			for _, t := range local(s) {
				ft.exported[t] = true
			}
		}
	}
}

func baseTypeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.StarExpr:
		return baseTypeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return baseTypeName(t.X)
	case *ast.IndexListExpr:
		return baseTypeName(t.X)
	}
	return ""
}

// featureOf returns the feature whose directory contains p (p itself, or an
// ancestor package), preferring the deepest.
func (a *analyzer) featureOf(p *pkg) *pkg {
	var best *pkg
	for _, fp := range a.feats {
		if p.importPath == fp.importPath || strings.HasPrefix(p.importPath, fp.importPath+"/") {
			if best == nil || len(fp.importPath) > len(best.importPath) {
				best = fp
			}
		}
	}
	return best
}

func isPlatform(p *pkg) bool {
	r := "/" + p.rel + "/"
	return strings.Contains(r, "/pkg/platform/")
}

func (a *analyzer) check(p *pkg) []Violation {
	var vs []Violation
	own := a.featureOf(p)
	isMain := p.name == "main"
	usedFeatures := map[string]token.Position{}

	for _, f := range p.files {
		for _, spec := range f.Imports {
			ip, alias := importName(spec)
			q, ok := a.pkgs[ip]
			if !ok || q == p {
				continue
			}
			target := a.featureOf(q)
			if target == nil {
				continue
			}
			pos := a.pos(spec.Pos())
			if isPlatform(p) {
				vs = append(vs, Violation{Rule: RulePlatform, Pos: pos,
					Message: fmt.Sprintf("platform package %s imports feature package %s", p.importPath, ip),
					Hint:    "pkg/platform must not depend on features; move the shared code into pkg/platform or invert the dependency with an interface"})
				continue
			}
			if own == target {
				continue // inside the same feature
			}
			if q != target {
				vs = append(vs, Violation{Rule: RuleImpl, Pos: pos,
					Message: fmt.Sprintf("%s imports %s, an implementation package of feature %q", p.importPath, ip, target.feature.modName),
					Hint:    fmt.Sprintf("depend on %s and use only what its ModuleDef exports (%s)", target.importPath, strings.Join(sortedSet(target.feature.exported), ", "))})
				continue
			}
			if alias == "_" || alias == "." {
				continue
			}
			// q is a feature root: check every selector through this import.
			ast.Inspect(f, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				x, ok := sel.X.(*ast.Ident)
				if !ok || x.Name != alias {
					return true
				}
				name := sel.Sel.Name
				if name != target.feature.symbol {
					if _, seen := usedFeatures[target.importPath]; !seen {
						usedFeatures[target.importPath] = a.pos(sel.Pos())
					}
				}
				if isMain || target.feature.exported[name] {
					return true
				}
				vs = append(vs, Violation{Rule: RuleExports, Pos: a.pos(sel.Pos()),
					Message: fmt.Sprintf("%s.%s is not exported by module %q", alias, name, target.feature.modName),
					Hint: fmt.Sprintf("add %s to the Exports of %s.%s, or use an exported symbol: %s",
						name, alias, target.feature.symbol, strings.Join(sortedSet(target.feature.exported), ", "))})
				return true
			})
		}
	}

	// A feature root that uses another feature must import its module.
	if p.feature != nil {
		for ip, pos := range usedFeatures {
			declared := false
			for _, imp := range p.feature.imports {
				if imp == ip {
					declared = true
				}
			}
			if !declared {
				tf := a.pkgs[ip].feature
				vs = append(vs, Violation{Rule: RuleImports, Pos: pos,
					Message: fmt.Sprintf("feature %q uses module %q but its ModuleDef does not import it", p.feature.modName, tf.modName),
					Hint:    fmt.Sprintf("add %s.%s to Imports in %s", pathBase(ip), tf.symbol, p.feature.pos)})
			}
		}
	}
	return vs
}

func (a *analyzer) pos(p token.Pos) token.Position {
	pos := a.fset.Position(p)
	if rel, err := filepath.Rel(a.root, pos.Filename); err == nil {
		pos.Filename = filepath.ToSlash(rel)
	}
	return pos
}

func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
