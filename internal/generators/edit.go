package generators

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/fessalonline/garmi/internal/workspace"
)

// AddToModuleList adds item to the ModuleDef list field (Providers,
// Controllers, Exports, Imports) in a module.go source, creating the field if
// needed. It is a no-op if the item is already listed.
func AddToModuleList(src []byte, field, item string) ([]byte, bool, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "module.go", src, parser.ParseComments)
	if err != nil {
		return nil, false, err
	}
	var lit *ast.CompositeLit
	ast.Inspect(f, func(n ast.Node) bool {
		if cl, ok := n.(*ast.CompositeLit); ok && lit == nil {
			if sel, ok := cl.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "ModuleDef" {
				lit = cl
				return false
			}
		}
		return true
	})
	if lit == nil {
		return nil, false, errors.New("no modkit.ModuleDef literal found")
	}
	off := func(p token.Pos) int { return fset.Position(p).Offset }
	var out bytes.Buffer
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if k, ok := kv.Key.(*ast.Ident); !ok || k.Name != field {
			continue
		}
		list, ok := kv.Value.(*ast.CompositeLit)
		if !ok {
			return nil, false, fmt.Errorf("%s is not a composite literal", field)
		}
		for _, e := range list.Elts {
			if render(fset, e) == item {
				return src, false, nil
			}
		}
		if len(list.Elts) == 0 {
			i := off(list.Lbrace) + 1
			out.Write(src[:i])
			out.WriteString(item)
			out.Write(src[i:])
		} else {
			i := off(list.Elts[len(list.Elts)-1].End())
			out.Write(src[:i])
			out.WriteString(", " + item)
			out.Write(src[i:])
		}
		b, err := format.Source(out.Bytes())
		return b, true, err
	}
	typ := "any"
	if field == "Imports" {
		typ = render(fset, lit.Type.(*ast.SelectorExpr).X) + ".Module"
	}
	i := off(lit.Rbrace)
	out.Write(src[:i])
	fmt.Fprintf(&out, "\t%s: []%s{%s},\n", field, typ, item)
	out.Write(src[i:])
	b, err := format.Source(out.Bytes())
	return b, true, err
}

func render(fset *token.FileSet, n ast.Node) string {
	var b bytes.Buffer
	_ = format.Node(&b, fset, n)
	return b.String()
}

// AddGoWorkUse adds `use ./dir` to a go.work source if missing.
func AddGoWorkUse(src []byte, dir string) []byte {
	dir = "./" + strings.TrimPrefix(dir, "./")
	lines := strings.Split(string(src), "\n")
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "use "+dir || t == dir {
			return src
		}
	}
	for i, l := range lines {
		if strings.TrimSpace(l) == "use (" {
			for j := i + 1; j < len(lines); j++ {
				if strings.TrimSpace(lines[j]) == ")" {
					lines = append(lines[:j], append([]string{"\t" + dir}, lines[j:]...)...)
					return []byte(strings.Join(lines, "\n"))
				}
			}
		}
	}
	s := strings.TrimRight(string(src), "\n")
	return []byte(s + "\n\nuse " + dir + "\n")
}

// resolveProject picks the project named in opts (or the only project).
func resolveProject(ws *workspace.Workspace, name string) (*workspace.Project, error) {
	if name != "" {
		return ws.MustProject(name)
	}
	if len(ws.Projects) == 1 {
		return ws.Projects[0], nil
	}
	return nil, fmt.Errorf("--project is required (projects: %s)", strings.Join(ws.Names(), ", "))
}

// moduleDir locates a feature directory (relative to the workspace root) in
// the project: one with a hand-written module.go, or with Go files whose
// module `garmi g wire` infers (ADR 0007).
func moduleDir(ws *workspace.Workspace, p *workspace.Project, module string) (string, error) {
	if module == "" {
		return "", errors.New("--module is required")
	}
	rel := path.Join(p.Rel, PkgName(module))
	if !featureDir(ws.Root, rel) {
		return "", fmt.Errorf("module %q not found: %s has no Go files (create it with `garmi g module %s --project %s`)", module, rel, module, p.Name)
	}
	return rel, nil
}

// featureDir reports whether rel holds a module.go or any non-test Go file.
func featureDir(root, rel string) bool {
	if exists(root, path.Join(rel, "module.go")) {
		return true
	}
	names, _ := readDir(root, rel)
	for _, n := range names {
		if strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
			return true
		}
	}
	return false
}

// explicitModule reports whether the feature at dir declares its module by
// hand in module.go; otherwise `garmi g wire` infers it.
func explicitModule(root, dir string) bool { return exists(root, path.Join(dir, "module.go")) }

func sortedUnique(s []string) []string {
	sort.Strings(s)
	out := s[:0]
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// addImport adds an import of importPath to a Go source if it is missing:
// into the first parenthesized import block, or as a new import declaration
// after the package clause.
func addImport(src []byte, importPath string) ([]byte, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.ImportsOnly|parser.ParseComments)
	if err != nil {
		return nil, err
	}
	for _, imp := range f.Imports {
		if imp.Path.Value == strconv.Quote(importPath) {
			return src, nil
		}
	}
	at, text := fset.Position(f.Name.End()).Offset, "\n\nimport "+strconv.Quote(importPath)+"\n"
	for _, d := range f.Decls {
		if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.IMPORT && gd.Lparen.IsValid() {
			at, text = fset.Position(gd.Lparen).Offset+1, "\n\t"+strconv.Quote(importPath)
			break
		}
	}
	out := append(append(append([]byte{}, src[:at]...), text...), src[at:]...)
	return format.Source(out)
}

// RemoveFromModuleList removes item from a ModuleDef list field in a
// module.go source. It is a no-op if the item is not listed.
func RemoveFromModuleList(src []byte, field, item string) ([]byte, bool, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "module.go", src, parser.ParseComments)
	if err != nil {
		return nil, false, err
	}
	var list *ast.CompositeLit
	ast.Inspect(f, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		if k, ok := kv.Key.(*ast.Ident); ok && k.Name == field {
			if cl, ok := kv.Value.(*ast.CompositeLit); ok && list == nil {
				list = cl
			}
		}
		return true
	})
	if list == nil {
		return src, false, nil
	}
	off := func(p token.Pos) int { return fset.Position(p).Offset }
	for i, e := range list.Elts {
		if render(fset, e) != item {
			continue
		}
		start, end := off(e.Pos()), off(e.End())
		switch {
		case i+1 < len(list.Elts):
			end = off(list.Elts[i+1].Pos())
		case i > 0:
			start = off(list.Elts[i-1].End())
		}
		out := append(append([]byte{}, src[:start]...), src[end:]...)
		b, err := format.Source(out)
		return b, true, err
	}
	return src, false, nil
}
