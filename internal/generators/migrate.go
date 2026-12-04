package generators

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/fessalonline/garmi/internal/workspace"
)

func init() {
	register(Generator{Name: "migrate", Short: "Migrate a NestJS app (modules), Express routes (handlers) or Next.js pages into Garmi (--from)", Run: genMigrate})
}

// migrateSource is the source tree of a migration.
type migrateSource struct {
	root  string
	files map[string]string // slash path relative to root -> content
}

func readSource(dir string, exts ...string) (*migrateSource, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("migrate: source %s: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("migrate: source %s is not a directory", dir)
	}
	s := &migrateSource{root: dir, files: map[string]string{}}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", "dist", ".next", ".git", "build", "coverage":
				return filepath.SkipDir
			}
			return nil
		}
		for _, e := range exts {
			if strings.HasSuffix(p, e) && !strings.HasSuffix(p, ".d.ts") && !strings.Contains(p, ".spec.") && !strings.Contains(p, ".test.") {
				b, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				rel, _ := filepath.Rel(dir, p)
				s.files[filepath.ToSlash(rel)] = string(b)
			}
		}
		return nil
	})
	return s, err
}

func (s *migrateSource) sorted() []string {
	out := make([]string, 0, len(s.files))
	for f := range s.files {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func genMigrate(ctx *Context, o Options) (*Plan, error) {
	if o.Source == "" {
		return nil, errors.New("migrate: give the source directory, e.g. `garmi g migrate ./legacy/src --from=nestjs -p api`")
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	switch o.From {
	case "nestjs":
		return migrateNest(ctx, proj, o)
	case "express":
		return migrateExpress(ctx, proj, o)
	case "nextjs":
		return migrateNext(ctx, proj, o)
	case "":
		return nil, errors.New("migrate: --from is required: nestjs, express or nextjs")
	}
	return nil, fmt.Errorf("migrate: --from must be nestjs, express or nextjs, got %q", o.From)
}

// --- Go emission helpers ----------------------------------------------------------------

var initialisms = map[string]string{"id": "ID", "url": "URL", "api": "API", "http": "HTTP", "json": "JSON", "uuid": "UUID", "sql": "SQL", "ip": "IP", "html": "HTML"}

// goIdent converts a TS/JS name to an exported Go identifier.
func goIdent(s string) string {
	var b strings.Builder
	for _, w := range words(s) {
		if v, ok := initialisms[w]; ok {
			b.WriteString(v)
		} else {
			b.WriteString(strings.ToUpper(w[:1]) + w[1:])
		}
	}
	out := b.String()
	if out == "" || out[0] >= '0' && out[0] <= '9' {
		out = "X" + out
	}
	return out
}

// goLocal converts a name to an unexported Go identifier that is not a keyword.
func goLocal(s string) string {
	id := goIdent(s)
	for _, v := range initialisms {
		if strings.HasPrefix(id, v) && (len(id) == len(v) || id[len(v)] >= 'A' && id[len(v)] <= 'Z') {
			id = strings.ToLower(v) + id[len(v):]
			break
		}
	}
	id = strings.ToLower(id[:1]) + id[1:]
	switch id {
	case "type", "func", "map", "range", "go", "select", "case", "default", "chan", "interface", "package", "import", "var", "const", "return", "ctx", "w", "r", "err":
		id += "_"
	}
	return id
}

var stringLiteralUnion = regexp.MustCompile(`^\s*('[^']*'|"[^"]*")(\s*\|\s*('[^']*'|"[^"]*"))*\s*$`)

// goType maps a TypeScript type to Go. known are the migrated type names.
func goType(t string, known map[string]bool) (string, bool) {
	t = strings.TrimSpace(t)
	if inner, ok := strings.CutPrefix(t, "Promise<"); ok && strings.HasSuffix(inner, ">") {
		t = strings.TrimSpace(strings.TrimSuffix(inner, ">"))
	}
	if t == "" || t == "void" || t == "undefined" || t == "never" {
		return "", true
	}
	// Optional unions: "X | null | undefined".
	if strings.Contains(t, "|") && !stringLiteralUnion.MatchString(t) {
		var rest []string
		for _, p := range splitTop(t, '|') {
			if p = strings.TrimSpace(p); p != "null" && p != "undefined" {
				rest = append(rest, p)
			}
		}
		if len(rest) == 1 {
			return goType(rest[0], known)
		}
		return "any", false
	}
	if stringLiteralUnion.MatchString(t) {
		return "string", true
	}
	if elem, ok := strings.CutSuffix(t, "[]"); ok {
		g, exact := goType(elem, known)
		return "[]" + g, exact
	}
	if inner, ok := strings.CutPrefix(t, "Array<"); ok && strings.HasSuffix(inner, ">") {
		g, exact := goType(strings.TrimSuffix(inner, ">"), known)
		return "[]" + g, exact
	}
	switch t {
	case "string":
		return "string", true
	case "number":
		return "float64", true
	case "bigint":
		return "int64", true
	case "boolean":
		return "bool", true
	case "Date":
		return "time.Time", true
	case "any", "unknown", "object":
		return "any", false
	}
	if strings.HasPrefix(t, "Record<") {
		return "map[string]any", false
	}
	if known[t] {
		return t, true
	}
	return "any", false
}

func zeroOf(t string) string {
	switch {
	case t == "string":
		return `""`
	case t == "float64" || t == "int64":
		return "0"
	case t == "bool":
		return "false"
	case t == "time.Time":
		return "time.Time{}"
	case strings.HasPrefix(t, "[]") || strings.HasPrefix(t, "map[") || t == "any":
		return "nil"
	}
	return t + "{}"
}

type goFile struct {
	pkg     string
	imports map[string]bool
	body    bytes.Buffer
}

func newGoFile(pkg string) *goFile { return &goFile{pkg: pkg, imports: map[string]bool{}} }

func (f *goFile) printf(format string, a ...any) { fmt.Fprintf(&f.body, format, a...) }

func (f *goFile) bytes(header string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(header)
	fmt.Fprintf(&b, "package %s\n\n", f.pkg)
	if len(f.imports) > 0 {
		var imps []string
		for i := range f.imports {
			imps = append(imps, i)
		}
		sort.Strings(imps)
		b.WriteString("import (\n")
		for _, i := range imps {
			fmt.Fprintf(&b, "\t%q\n", i)
		}
		b.WriteString(")\n\n")
	}
	b.Write(f.body.Bytes())
	out, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("migrate: generated code does not format (%w):\n%s", err, b.String())
	}
	return out, nil
}

func (f *goFile) usesTypes(types ...string) {
	for _, t := range types {
		if strings.Contains(t, "time.Time") {
			f.imports["time"] = true
		}
	}
}

// --- NestJS ------------------------------------------------------------------------------

type nestModule struct {
	name                                     string // UsersModule
	dir                                      string // source dir of the module file
	file                                     string
	controllers, providers, exports, imports []string
}

var listRE = regexp.MustCompile(`(\w+)\s*:\s*\[([^\]]*)\]`)

func parseNestModule(c *tsClass, file string) nestModule {
	d, _ := c.decorator("Module")
	m := nestModule{name: c.Name, dir: path.Dir(file), file: file}
	for _, l := range listRE.FindAllStringSubmatch(d.Args, -1) {
		var items []string
		for _, it := range strings.Split(l[2], ",") {
			if it = strings.TrimSpace(it); regexp.MustCompile(`^\w+$`).MatchString(it) {
				items = append(items, it)
			}
		}
		switch l[1] {
		case "controllers":
			m.controllers = items
		case "providers":
			m.providers = items
		case "exports":
			m.exports = items
		case "imports":
			m.imports = items
		}
	}
	return m
}

func migrateNest(ctx *Context, proj *workspace.Project, o Options) (*Plan, error) {
	src, err := readSource(o.Source, ".ts")
	if err != nil {
		return nil, err
	}
	classes := map[string]*tsClass{}
	var modules []nestModule
	for _, f := range src.sorted() {
		for _, c := range scanClasses(src.files[f], f) {
			if _, ok := c.decorator("Module"); ok {
				modules = append(modules, parseNestModule(c, f))
				continue
			}
			if _, dup := classes[c.Name]; !dup {
				classes[c.Name] = c
			}
		}
	}
	if len(modules) == 0 {
		return nil, fmt.Errorf("migrate: no @Module classes found under %s", o.Source)
	}
	if proj.GoModule == "" {
		return nil, fmt.Errorf("project %s has no go.mod", proj.Name)
	}
	p := &Plan{}
	for _, m := range modules {
		if len(m.controllers)+len(m.providers) == 0 {
			p.Notes = append(p.Notes, fmt.Sprintf("skipped %s (%s): no controllers or providers", m.name, m.file))
			continue
		}
		if err := emitNestModule(ctx, p, proj, m, classes); err != nil {
			return nil, err
		}
	}
	p.Notes = append(p.Notes,
		"migrated method bodies return ErrNotImplemented (HTTP 501); search for `TODO(migrate)` and port the logic",
		fmt.Sprintf("wire the modules: garmi g wire --project %s", proj.Name))
	return p, nil
}

type nestCtx struct {
	pkg     string
	known   map[string]bool // migrated DTO/entity type names
	classes map[string]*tsClass
	mine    map[string]bool // service classes of this module
}

func emitNestModule(ctx *Context, p *Plan, proj *workspace.Project, m nestModule, classes map[string]*tsClass) error {
	base := strings.TrimSuffix(m.name, "Module")
	pkg := PkgName(base)
	dir := path.Join(proj.Rel, pkg)
	if exists(ctx.Root, dir+"/module.go") {
		return fmt.Errorf("migrate: module %s already exists at %s", base, dir)
	}
	nc := &nestCtx{pkg: pkg, known: map[string]bool{}, classes: classes, mine: map[string]bool{}}
	for _, s := range m.providers {
		nc.mine[s] = true
	}
	// DTOs and entities: undecorated classes and interfaces under the module directory.
	var types []*tsClass
	for _, c := range sortedClasses(classes) {
		if (c.Interface || len(c.Decorators) == 0) && strings.HasPrefix(c.File, m.dir+"/") {
			types = append(types, c)
			nc.known[c.Name] = true
		}
	}

	// types.go
	tf := newGoFile(pkg)
	tf.imports["errors"] = true
	tf.imports["encoding/json"] = true
	tf.imports["net/http"] = true
	tf.printf("// ErrNotImplemented is returned by migrated methods whose logic has not been ported yet.\n")
	tf.printf("var ErrNotImplemented = errors.New(%q)\n\n", pkg+": not implemented yet (migrated from NestJS)")
	for _, c := range types {
		tf.printf("// %s was migrated from %s.\ntype %s struct {\n", c.Name, c.File, c.Name)
		for _, f := range c.Members {
			if f.Method {
				continue
			}
			t, exact := goType(f.Type, nc.known)
			if t == "" {
				t = "any"
			}
			tf.usesTypes(t)
			tag := f.Name
			if f.Optional {
				tag += ",omitempty"
			}
			comment := ""
			if !exact {
				comment = " // TODO(migrate): was " + f.Type
			}
			tf.printf("\t%s %s `json:%q`%s\n", goIdent(f.Name), t, tag, comment)
		}
		tf.printf("}\n\n")
	}
	tf.printf(`func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	if errors.Is(err, ErrNotImplemented) {
		status = http.StatusNotImplemented
	}
	http.Error(w, err.Error(), status)
}
`)
	b, err := tf.bytes(fmt.Sprintf("// Code migrated by `garmi g migrate --from=nestjs` from %s.\n\n", m.file))
	if err != nil {
		return err
	}
	p.add(dir+"/types.go", b)

	var providers, controllers, exports []string
	for _, name := range m.providers {
		c, ok := classes[name]
		if !ok {
			p.Notes = append(p.Notes, fmt.Sprintf("%s: provider %s not found (custom providers are not migrated)", m.name, name))
			continue
		}
		b, err := emitNestService(nc, c)
		if err != nil {
			return err
		}
		p.add(fmt.Sprintf("%s/%s.go", dir, Snake(name)), b)
		providers = append(providers, "New"+name)
		for _, e := range m.exports {
			if e == name {
				exports = append(exports, "New"+name)
			}
		}
	}
	for _, name := range m.controllers {
		c, ok := classes[name]
		if !ok {
			p.Notes = append(p.Notes, fmt.Sprintf("%s: controller %s not found", m.name, name))
			continue
		}
		b, notes, err := emitNestController(nc, c)
		if err != nil {
			return err
		}
		p.Notes = append(p.Notes, notes...)
		p.add(fmt.Sprintf("%s/%s.go", dir, Snake(name)), b)
		controllers = append(controllers, "New"+name)
	}

	mf := newGoFile(pkg)
	mf.imports["github.com/fessalonline/garmi/pkg/modkit"] = true
	mf.printf("// Module was migrated from %s (%s).\n", m.name, m.file)
	if len(m.imports) > 0 {
		mf.printf("// TODO(migrate): the NestJS module imported %s; add the matching Garmi modules to Imports.\n", strings.Join(m.imports, ", "))
	}
	mf.printf("var Module = modkit.ModuleDef{\n\tName: %q,\n\tImports: []modkit.Module{},\n\tProviders: []any{%s},\n\tControllers: []any{%s},\n\tExports: []any{%s},\n}\n",
		Kebab(base), strings.Join(providers, ", "), strings.Join(controllers, ", "), strings.Join(exports, ", "))
	b, err = mf.bytes(fmt.Sprintf("// Package %s was migrated by `garmi g migrate --from=nestjs` from %s.\n", pkg, m.file))
	if err != nil {
		return err
	}
	p.add(dir+"/module.go", b)
	return nil
}

func sortedClasses(m map[string]*tsClass) []*tsClass {
	out := make([]*tsClass, 0, len(m))
	for _, c := range m {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// deps returns the constructor parameters that are services of this module.
func (nc *nestCtx) deps(c *tsClass) (fields []tsParam, skipped []string) {
	for _, m := range c.Members {
		if !m.Method || m.Name != "constructor" {
			continue
		}
		for _, p := range m.Params {
			if nc.mine[p.Type] {
				fields = append(fields, p)
			} else {
				skipped = append(skipped, p.Name+": "+p.Type)
			}
		}
	}
	return fields, skipped
}

type goSig struct {
	params []struct{ name, typ string }
	result string
}

func (nc *nestCtx) signature(m tsMember) goSig {
	var s goSig
	for _, p := range m.Params {
		t, _ := goType(p.Type, nc.known)
		if t == "" {
			t = "any"
		}
		s.params = append(s.params, struct{ name, typ string }{goLocal(p.Name), t})
	}
	s.result, _ = goType(m.Type, nc.known)
	if m.Type == "" {
		s.result = "any"
	}
	return s
}

func emitNestService(nc *nestCtx, c *tsClass) ([]byte, error) {
	f := newGoFile(nc.pkg)
	f.imports["context"] = true
	f.imports["fmt"] = true
	deps, skipped := nc.deps(c)
	f.printf("// %s was migrated from %s.\ntype %s struct {\n", c.Name, c.File, c.Name)
	for _, d := range deps {
		f.printf("\t%s *%s\n", goLocal(d.Name), d.Type)
	}
	f.printf("}\n\n")
	var params, assigns []string
	for _, d := range deps {
		params = append(params, goLocal(d.Name)+" *"+d.Type)
		assigns = append(assigns, goLocal(d.Name)+": "+goLocal(d.Name))
	}
	f.printf("// New%s constructs the service.\n", c.Name)
	if len(skipped) > 0 {
		f.printf("// TODO(migrate): constructor dependencies not migrated: %s.\n", strings.Join(skipped, ", "))
	}
	f.printf("func New%s(%s) *%s {\n\treturn &%s{%s}\n}\n\n", c.Name, strings.Join(params, ", "), c.Name, c.Name, strings.Join(assigns, ", "))
	for _, m := range c.Members {
		if !m.Method || m.Name == "constructor" || m.has("private") || m.has("protected") || m.has("static") || strings.HasPrefix(m.Name, "#") {
			continue
		}
		sig := nc.signature(m)
		var ps []string
		for _, p := range sig.params {
			ps = append(ps, p.name+" "+p.typ)
			f.usesTypes(p.typ)
		}
		f.usesTypes(sig.result)
		ret := "error"
		if sig.result != "" {
			ret = "(" + sig.result + ", error)"
		}
		f.printf("// %s was migrated from %s:%d.\n//\n// TODO(migrate): port the original body:\n", goIdent(m.Name), c.File, m.Line)
		for _, l := range strings.Split(strings.TrimSpace(m.Body), "\n") {
			if l = strings.TrimRight(l, " \t\r"); l != "" {
				f.printf("//\t%s\n", strings.TrimSpace(l))
			}
		}
		f.printf("func (s *%s) %s(%s) %s {\n", c.Name, goIdent(m.Name), strings.Join(append([]string{"ctx context.Context"}, ps...), ", "), ret)
		for _, p := range sig.params {
			f.printf("\t_ = %s\n", p.name)
		}
		errExpr := fmt.Sprintf("fmt.Errorf(\"%%w: %s.%s\", ErrNotImplemented)", c.Name, goIdent(m.Name))
		if sig.result != "" {
			f.printf("\treturn %s, %s\n}\n\n", zeroOf(sig.result), errExpr)
		} else {
			f.printf("\treturn %s\n}\n\n", errExpr)
		}
	}
	return f.bytes(fmt.Sprintf("// Code migrated by `garmi g migrate --from=nestjs` from %s.\n\n", c.File))
}

var httpDecorators = map[string]string{"Get": "GET", "Post": "POST", "Put": "PUT", "Patch": "PATCH", "Delete": "DELETE", "Head": "HEAD", "Options": "OPTIONS"}

var serviceCallRE = regexp.MustCompile(`this\.(\w+)\.(\w+)\(([^()]*)\)`)

func joinRoute(prefix, sub string) string {
	parts := []string{}
	for _, s := range []string{prefix, sub} {
		if s = strings.Trim(s, "/"); s != "" {
			parts = append(parts, s)
		}
	}
	return "/" + strings.Join(parts, "/")
}

func emitNestController(nc *nestCtx, c *tsClass) ([]byte, []string, error) {
	var notes []string
	cd, _ := c.decorator("Controller")
	prefix := unquote(cd.Args)
	if prefix == "" && strings.Contains(cd.Args, "path") {
		prefix = unquote(cd.Args[strings.Index(cd.Args, "path"):])
	}
	f := newGoFile(nc.pkg)
	f.imports["net/http"] = true
	deps, skipped := nc.deps(c)
	f.printf("// %s was migrated from %s.\ntype %s struct {\n", c.Name, c.File, c.Name)
	for _, d := range deps {
		f.printf("\t%s *%s\n", goLocal(d.Name), d.Type)
	}
	f.printf("}\n\n")
	var params, assigns []string
	depType := map[string]string{}
	for _, d := range deps {
		params = append(params, goLocal(d.Name)+" *"+d.Type)
		assigns = append(assigns, goLocal(d.Name)+": "+goLocal(d.Name))
		depType[d.Name] = d.Type
	}
	f.printf("// New%s constructs the controller.\n", c.Name)
	if len(skipped) > 0 {
		f.printf("// TODO(migrate): constructor dependencies not migrated: %s.\n", strings.Join(skipped, ", "))
	}
	f.printf("func New%s(%s) *%s {\n\treturn &%s{%s}\n}\n\n", c.Name, strings.Join(params, ", "), c.Name, c.Name, strings.Join(assigns, ", "))

	seen := map[string]bool{}
	for _, m := range c.Members {
		if !m.Method {
			continue
		}
		var verb, sub string
		status := "http.StatusOK"
		for _, d := range m.Decorators {
			if v, ok := httpDecorators[d.Name]; ok {
				verb, sub = v, unquote(d.Args)
			}
			if d.Name == "HttpCode" {
				status = strings.TrimSpace(d.Args)
				if _, err := fmt.Sscan(status, new(int)); err != nil {
					status = "http.StatusOK"
				}
			}
		}
		if verb == "" {
			continue
		}
		if verb == "POST" && status == "http.StatusOK" {
			status = "http.StatusCreated" // NestJS default for POST
		}
		route := joinRoute(prefix, sub)
		if strings.ContainsAny(route, "*?()") {
			notes = append(notes, fmt.Sprintf("%s.%s: route %s %s uses wildcards or regex; migrated without a route", c.Name, m.Name, verb, route))
			continue
		}
		name := goIdent(m.Name)
		if seen[name] {
			continue
		}
		seen[name] = true
		f.printf("// %s was migrated from %s:%d.\n//\n//go:route %s %s\n", name, c.File, m.Line, verb, route)
		f.printf("func (c *%s) %s(w http.ResponseWriter, r *http.Request) {\n", c.Name, name)

		// Inputs.
		vars := map[string]string{} // ts param name -> Go var holding a string or DTO
		varType := map[string]string{}
		for _, p := range m.Params {
			for _, d := range p.Decorators {
				g := goLocal(p.Name)
				switch d.Name {
				case "Param":
					key := unquote(d.Args)
					if key == "" {
						continue
					}
					f.printf("\t%s := r.PathValue(%q)\n", g, key)
					vars[p.Name], varType[p.Name] = g, "string"
				case "Query":
					key := unquote(d.Args)
					if key == "" {
						continue
					}
					f.printf("\t%s := r.URL.Query().Get(%q)\n", g, key)
					vars[p.Name], varType[p.Name] = g, "string"
				case "Body":
					t, _ := goType(p.Type, nc.known)
					if t == "" || t == "any" {
						t = "map[string]any"
					}
					f.imports["encoding/json"] = true
					f.usesTypes(t)
					f.printf("\tvar %s %s\n\tif err := json.NewDecoder(r.Body).Decode(&%s); err != nil {\n\t\thttp.Error(w, \"invalid body: \"+err.Error(), http.StatusBadRequest)\n\t\treturn\n\t}\n", g, t, g)
					vars[p.Name], varType[p.Name] = g, t
				}
			}
		}

		// Service call.
		called := false
		if mm := serviceCallRE.FindStringSubmatch(m.Body); mm != nil {
			svcType, ok := depType[mm[1]]
			svc := nc.classes[svcType]
			var target *tsMember
			if ok && svc != nil {
				for i := range svc.Members {
					if svc.Members[i].Method && svc.Members[i].Name == mm[2] && !svc.Members[i].has("private") {
						target = &svc.Members[i]
					}
				}
			}
			if target != nil {
				sig := nc.signature(*target)
				var args []string
				var conv strings.Builder
				argExprs := splitTop(mm[3], ',')
				okArgs := len(argExprs) <= len(sig.params)
				for i, a := range argExprs {
					if !okArgs {
						break
					}
					a = strings.TrimSpace(a)
					a = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(a, "+"), "Number("), ")")
					v, known := vars[a]
					want := sig.params[i].typ
					switch {
					case !known:
						okArgs = false
					case varType[a] == want:
						args = append(args, v)
					case varType[a] == "string" && want == "float64": // `+id` or Number(id)
						f.imports["strconv"] = true
						n := v + "Num"
						fmt.Fprintf(&conv, "\t%s, err := strconv.ParseFloat(%s, 64)\n\tif err != nil {\n\t\thttp.Error(w, %q, http.StatusBadRequest)\n\t\treturn\n\t}\n", n, v, a+" must be a number")
						args = append(args, n)
					default:
						okArgs = false
					}
				}
				for i := len(argExprs); okArgs && i < len(sig.params); i++ {
					args = append(args, zeroOf(sig.params[i].typ))
				}
				if okArgs {
					called = true
					f.body.WriteString(conv.String())
					call := fmt.Sprintf("c.%s.%s(%s)", goLocal(mm[1]), goIdent(mm[2]), strings.Join(append([]string{"r.Context()"}, args...), ", "))
					if sig.result != "" {
						f.printf("\tres, err := %s\n\tif err != nil {\n\t\twriteError(w, err)\n\t\treturn\n\t}\n\twriteJSON(w, %s, res)\n", call, status)
					} else {
						f.printf("\tif err := %s; err != nil {\n\t\twriteError(w, err)\n\t\treturn\n\t}\n\tw.WriteHeader(http.StatusNoContent)\n", call)
					}
				}
			}
		}
		if !called {
			for _, v := range sortedValues(vars) {
				f.printf("\t_ = %s\n", v)
			}
			f.printf("\t// TODO(migrate): port the original handler:\n")
			for _, l := range strings.Split(strings.TrimSpace(m.Body), "\n") {
				if l = strings.TrimSpace(l); l != "" {
					f.printf("\t//\t%s\n", l)
				}
			}
			f.printf("\twriteError(w, ErrNotImplemented)\n")
		}
		f.printf("}\n\n")
	}
	b, err := f.bytes(fmt.Sprintf("// Code migrated by `garmi g migrate --from=nestjs` from %s.\n\n", c.File))
	return b, notes, err
}

func sortedValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// --- Express ------------------------------------------------------------------------------

var (
	expressRouteRE = regexp.MustCompile(`\b(\w+)\.(get|post|put|patch|delete|head|options)\(\s*(['"` + "`" + `])([^'"` + "`" + `]+)['"` + "`" + `]\s*,`)
	expressUseRE   = regexp.MustCompile(`\.use\(\s*['"]([^'"]+)['"]\s*,\s*require\(\s*['"]([^'"]+)['"]\s*\)`)
	expressParamRE = regexp.MustCompile(`:(\w+)`)
)

func migrateExpress(ctx *Context, proj *workspace.Project, o Options) (*Plan, error) {
	src, err := readSource(o.Source, ".js", ".ts", ".mjs", ".cjs")
	if err != nil {
		return nil, err
	}
	if proj.GoModule == "" {
		return nil, fmt.Errorf("project %s has no go.mod", proj.Name)
	}
	// Mount prefixes: app.use('/api', require('./routes/users')).
	prefixes := map[string]string{}
	for _, f := range src.sorted() {
		for _, m := range expressUseRE.FindAllStringSubmatch(src.files[f], -1) {
			target := path.Clean(path.Join(path.Dir(f), m[2]))
			for _, ext := range []string{"", ".js", ".ts", ".mjs", ".cjs", "/index.js", "/index.ts"} {
				if _, ok := src.files[target+ext]; ok {
					prefixes[target+ext] = m[1]
				}
			}
		}
	}
	module := o.Module
	if module == "" {
		module = filepath.Base(filepath.Clean(o.Source))
	}
	pkg := PkgName(module)
	if pkg == "" {
		return nil, fmt.Errorf("migrate: cannot derive a module name from %s; pass --module", o.Source)
	}
	dir := path.Join(proj.Rel, pkg)
	if exists(ctx.Root, dir+"/module.go") {
		return nil, fmt.Errorf("migrate: module %s already exists at %s", pkg, dir)
	}
	p := &Plan{}
	var controllers []string
	for _, file := range src.sorted() {
		content := src.files[file]
		matches := expressRouteRE.FindAllStringSubmatchIndex(content, -1)
		if len(matches) == 0 {
			continue
		}
		base := strings.TrimSuffix(path.Base(file), path.Ext(file))
		if base == "index" {
			base = path.Base(path.Dir(file))
		}
		ctl := goIdent(base) + "Controller"
		f := newGoFile(pkg)
		f.imports["net/http"] = true
		f.printf("// %s was migrated from %s.\ntype %s struct{}\n\n// New%s constructs the controller.\nfunc New%s() *%s { return &%s{} }\n\n", ctl, file, ctl, ctl, ctl, ctl, ctl)
		seen := map[string]int{}
		for _, m := range matches {
			verb := strings.ToUpper(content[m[4]:m[5]])
			route := content[m[8]:m[9]]
			line := 1 + strings.Count(content[:m[0]], "\n")
			full := joinRoute(prefixes[file], route)
			if strings.ContainsAny(full, "*?()") {
				p.Notes = append(p.Notes, fmt.Sprintf("%s:%d: %s %s uses wildcards or regex; not migrated", file, line, verb, full))
				continue
			}
			name := handlerName(verb, full)
			seen[name]++
			if seen[name] > 1 {
				name = fmt.Sprintf("%s%d", name, seen[name])
			}
			f.printf("// %s was migrated from %s:%d.\n//\n//go:route %s %s\n", name, file, line, verb, full)
			f.printf("func (c *%s) %s(w http.ResponseWriter, r *http.Request) {\n", ctl, name)
			for _, pm := range expressParamRE.FindAllStringSubmatch(full, -1) {
				f.printf("\t_ = r.PathValue(%q)\n", pm[1])
			}
			f.printf("\t// TODO(migrate): port the handler registered at %s:%d.\n\thttp.Error(w, %q, http.StatusNotImplemented)\n}\n\n", file, line, "not implemented yet (migrated from Express)")
		}
		b, err := f.bytes(fmt.Sprintf("// Code migrated by `garmi g migrate --from=express` from %s.\n\n", file))
		if err != nil {
			return nil, err
		}
		p.add(fmt.Sprintf("%s/%s.go", dir, Snake(ctl)), b)
		controllers = append(controllers, "New"+ctl)
	}
	if len(controllers) == 0 {
		return nil, fmt.Errorf("migrate: no Express routes (router.get(…), app.post(…), …) found under %s", o.Source)
	}
	mf := newGoFile(pkg)
	mf.imports["github.com/fessalonline/garmi/pkg/modkit"] = true
	mf.printf("// Module holds the routes migrated from %s.\nvar Module = modkit.ModuleDef{\n\tName: %q,\n\tImports: []modkit.Module{},\n\tProviders: []any{},\n\tControllers: []any{%s},\n\tExports: []any{},\n}\n",
		filepath.ToSlash(o.Source), Kebab(module), strings.Join(controllers, ", "))
	b, err := mf.bytes(fmt.Sprintf("// Package %s was migrated by `garmi g migrate --from=express`.\n", pkg))
	if err != nil {
		return nil, err
	}
	p.add(dir+"/module.go", b)
	p.Notes = append(p.Notes, "handlers answer 501 until ported; search for `TODO(migrate)`",
		fmt.Sprintf("wire the module: garmi g wire --project %s", proj.Name))
	return p, nil
}

// handlerName builds "GetUsersByID" from GET /users/:id.
func handlerName(verb, route string) string {
	var b strings.Builder
	b.WriteString(goIdent(strings.ToLower(verb)))
	for _, seg := range strings.Split(strings.Trim(route, "/"), "/") {
		if seg == "" {
			continue
		}
		if p, ok := strings.CutPrefix(seg, ":"); ok {
			b.WriteString("By" + goIdent(p))
		} else {
			b.WriteString(goIdent(seg))
		}
	}
	if b.Len() == len(verb) {
		b.WriteString("Root")
	}
	return b.String()
}

// --- Next.js ------------------------------------------------------------------------------

var nextExts = []string{".tsx", ".jsx", ".ts", ".js"}

func migrateNext(ctx *Context, proj *workspace.Project, o Options) (*Plan, error) {
	if !exists(ctx.Root, proj.Rel+"/pages") {
		return nil, fmt.Errorf("project %s has no pages/ directory; migrate Next.js pages into a web app (`garmi g app <name> --kind web`)", proj.Name)
	}
	src, err := readSource(o.Source, nextExts...)
	if err != nil {
		return nil, err
	}
	layout := ""
	if exists(ctx.Root, proj.Rel+"/layouts/main.gox") {
		layout = "main"
	}
	p := &Plan{}
	targets := map[string]string{}
	for _, f := range src.sorted() {
		ext := path.Ext(f)
		rel := strings.TrimSuffix(f, ext)
		var route string
		switch {
		case strings.HasPrefix(rel, "pages/") || strings.HasPrefix(rel, "src/pages/"):
			r := rel[strings.Index(rel, "pages/")+len("pages/"):]
			b := path.Base(r)
			if strings.HasPrefix(r, "api/") {
				p.Notes = append(p.Notes, fmt.Sprintf("%s: API route; migrate it with `garmi g migrate --from=express` or a controller", f))
				continue
			}
			if b == "_app" || b == "_document" || b == "_error" || b == "404" || b == "500" {
				p.Notes = append(p.Notes, fmt.Sprintf("%s: port it into layouts/main.gox or a page by hand", f))
				continue
			}
			route = r
		case strings.HasPrefix(rel, "app/") || strings.HasPrefix(rel, "src/app/"):
			r := rel[strings.Index(rel, "app/")+len("app/"):]
			switch path.Base(r) {
			case "page":
				route = strings.TrimSuffix(strings.TrimSuffix(r, "page"), "/")
				if route == "" {
					route = "index"
				}
			case "layout":
				p.Notes = append(p.Notes, fmt.Sprintf("%s: port the layout into layouts/main.gox", f))
				continue
			default:
				continue // components, route handlers, loading/error files
			}
		default:
			continue
		}
		// Drop route groups "(marketing)"; reject catch-all segments.
		var segs []string
		catchAll := false
		for _, s := range strings.Split(route, "/") {
			if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
				continue
			}
			if strings.HasPrefix(s, "[...") || strings.HasPrefix(s, "[[...") {
				catchAll = true
			}
			segs = append(segs, s)
		}
		if catchAll {
			p.Notes = append(p.Notes, fmt.Sprintf("%s: catch-all routes are not supported by file-system routing; not migrated", f))
			continue
		}
		if len(segs) == 0 {
			segs = []string{"index"}
		}
		target := strings.Join(segs, "/") + ".gox"
		if prev, dup := targets[target]; dup {
			p.Notes = append(p.Notes, fmt.Sprintf("%s: maps to pages/%s like %s; not migrated", f, target, prev))
			continue
		}
		targets[target] = f
		out := path.Join(proj.Rel, "pages", target)
		if exists(ctx.Root, out) {
			p.Notes = append(p.Notes, fmt.Sprintf("%s: pages/%s already exists; not migrated", f, target))
			continue
		}
		var b strings.Builder
		if layout != "" {
			fmt.Fprintf(&b, "---\nlayout: %s\n---\n", layout)
		}
		fmt.Fprintf(&b, "{{/* Migrated from %s by `garmi g migrate --from=nextjs`. TODO(migrate): port the JSX markup to HTML\n   with html/template actions ({{ .name }}); data fetching moves to the page's Data function or a controller. */}}\n", f)
		fmt.Fprintf(&b, "<h1>%s</h1>\n<p>Migrated from <code>%s</code>.</p>\n", goIdent(strings.ReplaceAll(strings.Trim(path.Base(strings.TrimSuffix(target, ".gox")), "[]"), "index", "home")), f)
		p.add(out, []byte(b.String()))
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("migrate: no Next.js pages (pages/**/*.tsx or app/**/page.tsx) found under %s", o.Source)
	}
	return p, nil
}
