package generators

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/fessalonline/garmi/internal/modinfer"
)

func init() {
	register(Generator{Name: "adapter", Short: "Create an adapter for a port in a module: method stubs, a test, and with --http a JSON client configured from the module's Config", Run: genAdapter})
}

// portMethod is one method of a port interface, rendered as Go source.
type portMethod struct {
	Name     string
	Params   []portParam
	Results  []string // types
	ErrLast  bool     // the last result is error
	Variadic bool     // the last parameter is ...T
}

type portParam struct {
	Name string
	Type string // for variadic, the element type is in Type and Variadic is set on the method
}

// genAdapter generates the adapter half of a port and adapter pair (ADR 0006).
func genAdapter(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	if o.Port == "" {
		return nil, fmt.Errorf("--port is required: the interface this adapter implements, e.g. --port Mailer")
	}
	if !isGoIdent(o.Port) || !ast.IsExported(o.Port) {
		return nil, fmt.Errorf("--port %q must be an exported Go identifier, e.g. Mailer", o.Port)
	}
	if o.Port == "Repository" {
		return nil, fmt.Errorf("persistence adapters come from `garmi g repository %s --engine sqlc|ent|gorm`", o.Module)
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	if _, err := projectFlavour(ctx, proj, "an adapter"); err != nil {
		return nil, err
	}
	dir, err := moduleDir(ctx.Workspace, proj, o.Module)
	if err != nil {
		return nil, err
	}
	if o.HTTP {
		if err := requireEnv(ctx, proj); err != nil {
			return nil, err
		}
	}
	typ := Pascal(o.Name)
	if typ == o.Port {
		return nil, fmt.Errorf("name the adapter after its implementation (e.g. smtp for a Mailer), not after the port %s", o.Port)
	}
	pkgs, err := parseProject(ctx.Root, proj)
	if err != nil {
		return nil, err
	}
	importPath := proj.GoModule
	if rel := strings.TrimPrefix(strings.TrimPrefix(dir, proj.Rel), "/"); rel != "" {
		importPath += "/" + rel
	}
	pk := pkgs[importPath]
	if pk == nil {
		return nil, fmt.Errorf("%s: no Go package found", dir)
	}
	pkgName := pk.name
	p := &Plan{}

	methods, imports, err := portMethods(pk, o.Port)
	if err != nil {
		return nil, err
	}
	if methods == nil {
		if err := addPort(ctx, p, dir, pkgName, o.Port); err != nil {
			return nil, err
		}
		methods = []portMethod{{Name: "Do", Params: []portParam{{Name: "ctx", Type: "context.Context"}}, Results: []string{"error"}, ErrLast: true}}
		imports = map[string]string{"context": "context"}
		p.Notes = append(p.Notes, fmt.Sprintf("created the %s port in %s/domain.go with one example method, Do; give it the methods the module needs and regenerate the adapter with --force", o.Port, dir))
	}

	// One provider per port per module.
	ctorName := "New" + typ
	exposed := false
	if !explicitModule(ctx.Root, dir) {
		var err error
		if exposed, err = replaceInferredProvider(ctx, p, pk, dir, o.Port, ctorName, o.Replace); err != nil {
			return nil, err
		}
	} else if feat, err := parseFeature(ctx.Root, pk); err != nil {
		return nil, err
	} else if feat != nil {
		for _, c := range feat.Providers {
			if c.Result == (typeRef{Path: importPath, Name: o.Port}) && c.Ident != ctorName {
				if !o.Replace {
					return nil, fmt.Errorf("%s already provides %s in %s/module.go; pass --replace to swap it for %s (its file stays)", c.Ident, o.Port, dir, ctorName)
				}
				src, err := planned(ctx, p, dir+"/module.go")
				if err != nil {
					return nil, err
				}
				out, _, err := RemoveFromModuleList(src, "Providers", c.Ident)
				if err != nil {
					return nil, err
				}
				p.update(dir+"/module.go", out)
				p.Notes = append(p.Notes, fmt.Sprintf("%s replaces %s as the %s provider; delete the old adapter's file when you no longer need it", ctorName, c.Ident, o.Port))
			}
		}
	}

	a := adapterSpec{Pkg: pkgName, Type: typ, Name: Kebab(o.Name), Port: o.Port, Methods: methods, Imports: imports, HTTP: o.HTTP, Exposed: exposed}
	if o.HTTP {
		prefix := configPrefix(o.Module)
		upper := strings.ToUpper(Snake(o.Name))
		var keys []configKey
		for _, spec := range []string{upper + "_BASE_URL:url", upper + "_TIMEOUT:duration=10s"} {
			k, err := parseConfigKey(spec, prefix)
			if err != nil {
				return nil, err
			}
			keys = append(keys, k)
		}
		a.BaseField, a.TimeoutField = keys[0].Field, keys[1].Field
		if err := configPlan(ctx, p, proj, dir, o.Module, keys); err != nil {
			return nil, err
		}
		p.Notes = append(p.Notes, fmt.Sprintf("set %s (required) and optionally %s; see %s/.env.example", keys[0].Env, keys[1].Env, proj.Rel))
	}
	file := dir + "/" + Snake(o.Name)
	src, err := a.source()
	if err != nil {
		return nil, fmt.Errorf("%s.go: %w", file, err)
	}
	p.add(file+".go", src)
	test, err := a.testSource()
	if err != nil {
		return nil, fmt.Errorf("%s_test.go: %w", file, err)
	}
	p.add(file+"_test.go", test)
	if err := addProvider(ctx, p, dir, "Providers", ctorName); err != nil {
		return nil, err
	}
	p.Notes = append(p.Notes, fmt.Sprintf("each %s method returns an error wrapping errors.ErrUnsupported until you write it; replace its case in %s_test.go with a real test as you do", typ, file))
	addWireStep(ctx, p, proj)
	return p, nil
}

func isGoIdent(s string) bool {
	if s == "" || token.IsKeyword(s) {
		return false
	}
	return token.IsIdentifier(s)
}

// portMethods finds `type <port> interface` in the package and returns its
// methods and the imports (name -> path) their types use. It returns nil
// methods if the package does not declare the port.
func portMethods(pk *parsedPkg, port string) ([]portMethod, map[string]string, error) {
	for _, f := range pk.files {
		for _, decl := range f.Decls {
			gd, ok := decl.(*ast.GenDecl)
			if !ok || gd.Tok != token.TYPE {
				continue
			}
			for _, sp := range gd.Specs {
				ts := sp.(*ast.TypeSpec)
				if ts.Name.Name != port {
					continue
				}
				it, ok := ts.Type.(*ast.InterfaceType)
				if !ok {
					return nil, nil, fmt.Errorf("%s is declared in %s but is not an interface; a port is an interface", port, pk.dir)
				}
				if ts.TypeParams != nil {
					return nil, nil, fmt.Errorf("%s is generic; generic ports are not supported", port)
				}
				fileImports := map[string]string{}
				for _, imp := range f.Imports {
					p, _ := strconv.Unquote(imp.Path.Value)
					name := path.Base(p)
					if imp.Name != nil {
						name = imp.Name.Name
					}
					fileImports[name] = p
				}
				used := map[string]string{}
				var methods []portMethod
				for _, m := range it.Methods.List {
					ft, ok := m.Type.(*ast.FuncType)
					if len(m.Names) == 0 || !ok {
						return nil, nil, fmt.Errorf("%s embeds %s; list its methods in %s instead", port, render(pk.fset, m.Type), port)
					}
					ast.Inspect(ft, func(n ast.Node) bool {
						if sel, ok := n.(*ast.SelectorExpr); ok {
							if id, ok := sel.X.(*ast.Ident); ok {
								if p, ok := fileImports[id.Name]; ok {
									used[id.Name] = p
								}
							}
						}
						return true
					})
					pm := portMethod{Name: m.Names[0].Name}
					for _, prm := range ft.Params.List {
						t := prm.Type
						if el, ok := t.(*ast.Ellipsis); ok {
							t, pm.Variadic = el.Elt, true
						}
						ts := render(pk.fset, t)
						if len(prm.Names) == 0 {
							pm.Params = append(pm.Params, portParam{Type: ts})
						}
						for _, n := range prm.Names {
							pm.Params = append(pm.Params, portParam{Name: n.Name, Type: ts})
						}
					}
					if ft.Results != nil {
						for _, r := range ft.Results.List {
							n := max(len(r.Names), 1)
							for range n {
								pm.Results = append(pm.Results, render(pk.fset, r.Type))
							}
						}
					}
					pm.ErrLast = len(pm.Results) > 0 && pm.Results[len(pm.Results)-1] == "error"
					methods = append(methods, pm)
				}
				if len(methods) == 0 {
					return nil, nil, fmt.Errorf("%s has no methods", port)
				}
				return methods, used, nil
			}
		}
	}
	return nil, nil, nil
}

// replaceInferredProvider enforces one provider per port in an inferred
// module. Another exported New* function returning the port is a conflict;
// with replace it is renamed to its unexported form in every file of the
// package, tests included, so it is no longer a provider, and its
// //go:expose moves to the new constructor (reported as exposed).
func replaceInferredProvider(ctx *Context, p *Plan, pk *parsedPkg, dir, port, ctorName string, replace bool) (bool, error) {
	var old *ast.FuncDecl
	for _, f := range pk.files {
		if modinfer.Generated(path.Base(pk.fset.Position(f.Package).Filename)) {
			continue
		}
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv != nil || fd.Name.Name == ctorName || !strings.HasPrefix(fd.Name.Name, "New") || fd.Type.Results == nil {
				continue
			}
			if id, ok := fd.Type.Results.List[0].Type.(*ast.Ident); ok && id.Name == port {
				old = fd
			}
		}
	}
	if old == nil {
		return false, nil
	}
	if !replace {
		return false, fmt.Errorf("%s already provides %s in %s; pass --replace to swap it for %s (its file stays)", old.Name.Name, port, dir, ctorName)
	}
	oldName := old.Name.Name
	newName := "new" + strings.TrimPrefix(oldName, "New")
	exposed := false
	names, err := readDir(ctx.Root, dir)
	if err != nil {
		return false, err
	}
	for _, n := range names {
		if !strings.HasSuffix(n, ".go") || modinfer.Generated(n) {
			continue
		}
		rel := dir + "/" + n
		src, err := planned(ctx, p, rel)
		if err != nil {
			return false, err
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, rel, src, parser.ParseComments)
		if err != nil {
			return false, err
		}
		changed := false
		ast.Inspect(f, func(x ast.Node) bool {
			if id, ok := x.(*ast.Ident); ok && id.Name == oldName {
				id.Name, changed = newName, true
			}
			return true
		})
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv != nil || fd.Name.Name != newName || fd.Doc == nil {
				continue
			}
			var keep []*ast.Comment
			for _, c := range fd.Doc.List {
				if strings.TrimSpace(c.Text) == modinfer.ExposeDirective {
					exposed, changed = true, true
					continue
				}
				keep = append(keep, c)
			}
			// Drop a "//" separator left before the removed directive.
			if len(keep) > 0 && strings.TrimSpace(keep[len(keep)-1].Text) == "//" {
				keep = keep[:len(keep)-1]
			}
			if len(keep) == 0 {
				for i, cg := range f.Comments {
					if cg == fd.Doc {
						f.Comments = append(f.Comments[:i], f.Comments[i+1:]...)
						break
					}
				}
				fd.Doc = nil
				continue
			}
			fd.Doc.List = keep
		}
		if !changed {
			continue
		}
		var b bytes.Buffer
		if err := format.Node(&b, fset, f); err != nil {
			return false, fmt.Errorf("%s: %w", rel, err)
		}
		p.update(rel, b.Bytes())
	}
	p.Notes = append(p.Notes, fmt.Sprintf("%s replaces %s as the %s provider: %s is renamed %s, so it is no longer a provider; delete the old adapter's file when you no longer need it", ctorName, oldName, port, oldName, newName))
	return exposed, nil
}

// addPort declares the port interface with one example method in the
// module's domain.go, creating the file if needed.
func addPort(ctx *Context, p *Plan, dir, pkg, port string) error {
	decl := fmt.Sprintf("\n// %s is a port: what this module needs from outside it. Adapters\n// (`garmi g adapter <name> --port %s`) implement it.\ntype %s interface {\n\tDo(ctx context.Context) error\n}\n", port, port, port)
	file := dir + "/domain.go"
	src, err := planned(ctx, p, file)
	if err != nil {
		src = []byte("package " + pkg + "\n\nimport \"context\"\n")
	} else if src, err = addImport(src, "context"); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	out, err := format.Source(append(src, decl...))
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	p.update(file, out)
	return nil
}

// adapterSpec renders an adapter and its test.
type adapterSpec struct {
	Pkg, Type, Name, Port   string
	Methods                 []portMethod
	Imports                 map[string]string // name -> path, used by the port's signatures
	HTTP                    bool
	BaseField, TimeoutField string
	Exposed                 bool // the constructor carries //go:expose
}

func (a adapterSpec) recv() string {
	used := map[string]bool{}
	for _, m := range a.Methods {
		for _, p := range m.Params {
			used[p.Name] = true
		}
	}
	for _, r := range []string{"a", "ad", "adapter"} {
		if !used[r] {
			return r
		}
	}
	return "self"
}

func importBlock(b *bytes.Buffer, imports map[string]string) {
	b.WriteString("import (\n")
	names := make([]string, 0, len(imports))
	for n := range imports {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return imports[names[i]] < imports[names[j]] })
	for _, n := range names {
		if n == path.Base(imports[n]) {
			fmt.Fprintf(b, "\t%q\n", imports[n])
		} else {
			fmt.Fprintf(b, "\t%s %q\n", n, imports[n])
		}
	}
	b.WriteString(")\n\n")
}

func (a adapterSpec) source() ([]byte, error) {
	imports := map[string]string{"errors": "errors", "fmt": "fmt"}
	for n, p := range a.Imports {
		imports[n] = p
	}
	if a.HTTP {
		for _, p := range []string{"bytes", "context", "encoding/json", "io", "net/http", "net/url"} {
			imports[path.Base(p)] = p
		}
	}
	r := a.recv()
	var b bytes.Buffer
	fmt.Fprintf(&b, "package %s\n\n", a.Pkg)
	importBlock(&b, imports)
	expose := ""
	if a.Exposed {
		expose = "//\n//go:expose\n"
	}
	if a.HTTP {
		fmt.Fprintf(&b, "// %s implements %s over HTTP. Its methods are stubs that return an error\n// wrapping errors.ErrUnsupported until they are written; do sends the requests.\n", a.Type, a.Port)
		fmt.Fprintf(&b, "type %s struct {\n\tbase *url.URL\n\thttp *http.Client\n}\n\n", a.Type)
		fmt.Fprintf(&b, "// New%s returns the %s adapter for %s, configured from Config.\n%sfunc New%s(cfg Config) %s {\n\treturn &%s{base: cfg.%s, http: &http.Client{Timeout: cfg.%s}}\n}\n\n",
			a.Type, a.Name, a.Port, expose, a.Type, a.Port, a.Type, a.BaseField, a.TimeoutField)
	} else {
		fmt.Fprintf(&b, "// %s implements %s. Its methods are stubs that return an error wrapping\n// errors.ErrUnsupported until they are written.\ntype %s struct{}\n\n", a.Type, a.Port, a.Type)
		fmt.Fprintf(&b, "// New%s returns the %s adapter for %s.\n%sfunc New%s() %s {\n\treturn &%s{}\n}\n\n", a.Type, a.Name, a.Port, expose, a.Type, a.Port, a.Type)
	}
	fmt.Fprintf(&b, "var _ %s = (*%s)(nil)\n", a.Port, a.Type)
	for _, m := range a.Methods {
		var params []string
		for i, p := range m.Params {
			n := p.Name
			if n == "" {
				n = "_"
			}
			t := p.Type
			if m.Variadic && i == len(m.Params)-1 {
				t = "..." + t
			}
			params = append(params, n+" "+t)
		}
		msg := fmt.Sprintf("%s.%s", Camel(a.Name), m.Name)
		fmt.Fprintf(&b, "\n// %s implements %s.\nfunc (%s *%s) %s(%s) ", m.Name, a.Port, r, a.Type, m.Name, strings.Join(params, ", "))
		switch len(m.Results) {
		case 0:
		case 1:
			b.WriteString(m.Results[0] + " ")
		default:
			b.WriteString("(" + strings.Join(m.Results, ", ") + ") ")
		}
		if !m.ErrLast {
			fmt.Fprintf(&b, "{\n\tpanic(fmt.Errorf(\"%s: %%w\", errors.ErrUnsupported))\n}\n", msg)
			continue
		}
		fmt.Fprintf(&b, "{\n\treturn %sfmt.Errorf(\"%s: %%w\", errors.ErrUnsupported)\n}\n", zeroPrefix(m.Results), msg)
	}
	if a.HTTP {
		fmt.Fprintf(&b, `
// do sends one request to path, relative to the base URL, with in encoded as
// JSON when it is not nil, and decodes a JSON response into out when it is
// not nil. A status of 300 or more is an error that includes the body.
func (%[1]s *%[2]s) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, %[1]s.base.JoinPath(path).String(), body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := %[1]s.http.Do(req)
	if err != nil {
		return fmt.Errorf("%[3]s: %%w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("%[3]s: %%s %%s: %%s: %%s", method, req.URL.Path, res.Status, bytes.TrimSpace(msg))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}
`, r, a.Type, a.Name)
	}
	return format.Source(b.Bytes())
}

// zeroPrefix returns "*new(T1), *new(T2), " for every result before the
// final error, so a stub can return zero values of any type.
func zeroPrefix(results []string) string {
	var b strings.Builder
	for _, t := range results[:len(results)-1] {
		fmt.Fprintf(&b, "*new(%s), ", t)
	}
	return b.String()
}

func (a adapterSpec) testSource() ([]byte, error) {
	imports := map[string]string{"errors": "errors", "testing": "testing"}
	argImports := map[string]bool{}
	for _, m := range a.Methods {
		for _, p := range m.Params {
			for n := range a.Imports {
				if strings.Contains(p.Type, n+".") {
					argImports[n] = true
				}
			}
		}
	}
	for n := range argImports {
		imports[n] = a.Imports[n]
	}
	if a.HTTP {
		for _, p := range []string{"context", "encoding/json", "net/http", "net/http/httptest", "net/url", "strings", "time"} {
			imports[path.Base(p)] = p
		}
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "package %s\n\n", a.Pkg)
	importBlock(&b, imports)
	fmt.Fprintf(&b, "// Test%sStubs checks that every method is still a stub. Replace a case with\n// a real test when you write its method.\nfunc Test%sStubs(t *testing.T) {\n\tadapter := &%s{}\n", a.Type, a.Type, a.Type)
	b.WriteString("\ttests := []struct {\n\t\tname string\n\t\tcall func() error\n\t}{\n")
	for _, m := range a.Methods {
		var args []string
		for i, p := range m.Params {
			if m.Variadic && i == len(m.Params)-1 {
				break
			}
			args = append(args, "*new("+p.Type+")")
		}
		call := fmt.Sprintf("adapter.%s(%s)", m.Name, strings.Join(args, ", "))
		if m.ErrLast {
			lhs := strings.Repeat("_, ", len(m.Results)-1) + "err"
			fmt.Fprintf(&b, "\t\t{%q, func() error { %s := %s; return err }},\n", m.Name, lhs, call)
		} else {
			fmt.Fprintf(&b, "\t\t{%q, func() (err error) {\n\t\t\tdefer func() { err, _ = recover().(error) }()\n\t\t\t%s\n\t\t\treturn nil\n\t\t}},\n", m.Name, call)
		}
	}
	b.WriteString("\t}\n\tfor _, tc := range tests {\n\t\tt.Run(tc.name, func(t *testing.T) {\n\t\t\tif err := tc.call(); !errors.Is(err, errors.ErrUnsupported) {\n\t\t\t\tt.Fatalf(\"err = %v, want errors.ErrUnsupported\", err)\n\t\t\t}\n\t\t})\n\t}\n}\n")
	if a.HTTP {
		fmt.Fprintf(&b, `
func Test%[1]sDo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/echo" {
			http.Error(w, "no such route", http.StatusNotFound)
			return
		}
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		_ = json.NewEncoder(w).Encode(map[string]string{"echo": in["name"]})
	}))
	defer srv.Close()
	base, err := url.Parse(srv.URL + "/v1")
	if err != nil {
		t.Fatal(err)
	}
	adapter := New%[1]s(Config{%[2]s: base, %[3]s: time.Second}).(*%[1]s)

	tests := []struct {
		name    string
		path    string
		want    string
		wantErr string
	}{
		{"ok", "/echo", "Ada", ""},
		{"error status", "/missing", "", "404 Not Found: no such route"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out map[string]string
			err := adapter.do(context.Background(), http.MethodPost, tc.path, map[string]string{"name": "Ada"}, &out)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %%v, want %%q", err, tc.wantErr)
				}
				return
			}
			if err != nil || out["echo"] != tc.want {
				t.Fatalf("out = %%v, err = %%v", out, err)
			}
		})
	}
}
`, a.Type, a.BaseField, a.TimeoutField)
	}
	return format.Source(b.Bytes())
}
