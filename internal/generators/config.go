package generators

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fessalonline/garmi/internal/workspace"
)

func init() {
	register(Generator{Name: "config", Short: "Create or extend a module's Config, read from the app's Env (--key NAME:type[=default], repeatable)", Run: genConfig})
}

// configKey is one --key NAME:type[=default] of `garmi g config`.
type configKey struct {
	Name     string // BASE_URL
	Env      string // PAYMENTS_BASE_URL
	Type     string // string | int | bool | duration | url | secret
	Field    string // BaseURL
	GoType   string // *url.URL
	Getter   string // URL
	Default  string // Go literal
	Raw      string // default as written, for .env.example
	Required bool   // no default
	Example  string // a valid value, for the generated test
}

var configKeyName = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// configTypes maps a key type to its Go type, Reader getter, zero default
// and a valid example value.
var configTypes = map[string][4]string{
	"string":   {"string", "String", `""`, "example"},
	"int":      {"int", "Int", "0", "42"},
	"bool":     {"bool", "Bool", "false", "true"},
	"duration": {"time.Duration", "Duration", "0", "5s"},
	"url":      {"*url.URL", "URL", `""`, "https://example.com"},
	"secret":   {"config.Secret", "Secret", `""`, "example-secret"},
}

// parseConfigKey parses NAME:type[=default] for a module's key prefix.
func parseConfigKey(spec, prefix string) (configKey, error) {
	nameType, def, hasDef := strings.Cut(spec, "=")
	name, typ, ok := strings.Cut(nameType, ":")
	if !ok {
		typ = "string"
	}
	k := configKey{Name: name, Env: prefix + "_" + name, Type: typ, Raw: def, Required: !hasDef}
	if !configKeyName.MatchString(name) {
		return k, fmt.Errorf("--key %q: the name must be upper-case letters, digits and '_', starting with a letter (e.g. BASE_URL)", spec)
	}
	t, ok := configTypes[typ]
	if !ok {
		return k, fmt.Errorf("--key %q: unknown type %q (want string, int, bool, duration, url or secret)", spec, typ)
	}
	k.GoType, k.Getter, k.Default, k.Example = t[0], t[1], t[2], t[3]
	k.Field = configField(name)
	if !hasDef {
		return k, nil
	}
	bad := func(want string) error { return fmt.Errorf("--key %q: default %q is not a valid %s", spec, def, want) }
	switch typ {
	case "string":
		k.Default = strconv.Quote(def)
	case "int":
		n, err := strconv.Atoi(def)
		if err != nil {
			return k, bad("integer")
		}
		k.Default = strconv.Itoa(n)
	case "bool":
		b, err := strconv.ParseBool(def)
		if err != nil {
			return k, bad("boolean")
		}
		k.Default = strconv.FormatBool(b)
	case "duration":
		d, err := time.ParseDuration(def)
		if err != nil {
			return k, bad("duration")
		}
		k.Default = durationLiteral(d)
	case "url":
		u, err := url.Parse(def)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return k, bad("absolute URL")
		}
		k.Default = strconv.Quote(def)
	case "secret":
		return k, fmt.Errorf("--key %q: a secret has no default; set it in the environment or .env", spec)
	}
	return k, nil
}

// durationLiteral renders d as Go source: 10s is "10 * time.Second".
func durationLiteral(d time.Duration) string {
	for _, u := range []struct {
		d    time.Duration
		name string
	}{{time.Hour, "Hour"}, {time.Minute, "Minute"}, {time.Second, "Second"}, {time.Millisecond, "Millisecond"}} {
		if d != 0 && d%u.d == 0 {
			if d == u.d {
				return "time." + u.name
			}
			return fmt.Sprintf("%d * time.%s", d/u.d, u.name)
		}
	}
	if d == 0 {
		return "0"
	}
	return fmt.Sprintf("time.Duration(%d)", int64(d))
}

var configInitialisms = map[string]string{"api": "API", "db": "DB", "dns": "DNS", "http": "HTTP", "https": "HTTPS", "id": "ID",
	"ip": "IP", "json": "JSON", "sql": "SQL", "tls": "TLS", "ttl": "TTL", "uri": "URI", "url": "URL", "uuid": "UUID"}

// configField turns BASE_URL into BaseURL.
func configField(name string) string {
	var b strings.Builder
	for _, w := range strings.Split(strings.ToLower(name), "_") {
		if w == "" {
			continue
		}
		if i, ok := configInitialisms[w]; ok {
			b.WriteString(i)
		} else {
			b.WriteString(strings.ToUpper(w[:1]) + w[1:])
		}
	}
	return b.String()
}

// configPrefix is a module's key prefix: PAYMENTS for payments.
func configPrefix(module string) string { return strings.ToUpper(Snake(module)) }

func genConfig(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	if _, err := projectFlavour(ctx, proj, "config"); err != nil {
		return nil, err
	}
	dir, err := moduleDir(ctx.Workspace, proj, o.Name)
	if err != nil {
		return nil, err
	}
	if err := requireEnv(ctx, proj); err != nil {
		return nil, err
	}
	var keys []configKey
	for _, spec := range o.Keys {
		k, err := parseConfigKey(spec, configPrefix(o.Name))
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	p := &Plan{}
	if err := configPlan(ctx, p, proj, dir, o.Name, keys); err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		p.Notes = append(p.Notes, fmt.Sprintf("Config has no keys yet: add them with `garmi g config %s -p %s --key NAME:type[=default]`", o.Name, proj.Name))
	}
	p.Notes = append(p.Notes, fmt.Sprintf("constructors in %s receive the settings by taking Config as a parameter", dir))
	addWireStep(ctx, p, proj)
	return p, nil
}

// requireEnv checks that an app has the Env external that NewConfig needs. A
// library is checked in the apps that import it.
func requireEnv(ctx *Context, proj *workspace.Project) error {
	if proj.Config != nil && proj.Config.Kind == "lib" {
		return nil
	}
	mainFile := path.Join(proj.Rel, "cmd", proj.Name, "main.go")
	pkgs, err := parseProject(ctx.Root, proj)
	if err != nil {
		return err
	}
	mainPkg := pkgs[proj.GoModule+"/cmd/"+proj.Name]
	if mainPkg == nil || mainPkg.name != "main" {
		return fmt.Errorf("%s has no composition root at %s", proj.Name, mainFile)
	}
	ext, err := findExternals(mainPkg)
	if err != nil {
		return err
	}
	for _, e := range ext {
		if isEnvExternal(e) {
			return nil
		}
	}
	return errors.New(envMissing(mainFile))
}

// configPlan adds keys to a module's Config: it creates config.go, its test
// and the NewConfig provider, or extends an existing config.go. It also
// lists the keys in the project's .env.example.
func configPlan(ctx *Context, p *Plan, proj *workspace.Project, dir, module string, keys []configKey) error {
	for i, k := range keys {
		for _, prev := range keys[:i] {
			if prev.Name == k.Name || prev.Field == k.Field {
				return fmt.Errorf("--key %s is given twice", k.Name)
			}
		}
	}
	file := dir + "/config.go"
	src, err := planned(ctx, p, file)
	switch {
	case err == nil:
		out, err := AddConfigKeys(src, keys)
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		p.update(file, out)
		test := dir + "/config_test.go"
		if tsrc, err := planned(ctx, p, test); err == nil {
			if out, ok := addConfigTestEnv(tsrc, keys); ok {
				p.update(test, out)
			} else if len(keys) > 0 {
				p.Notes = append(p.Notes, fmt.Sprintf("add the new keys to the test environment in %s", test))
			}
		}
	case exists(ctx.Root, dir+"/module.go"):
		data := featureData(proj, module)
		data["Module"] = Kebab(module)
		data["Prefix"] = configPrefix(module)
		data["Keys"] = keys
		var required []string
		imports := map[string]bool{}
		for _, k := range keys {
			if k.Required {
				required = append(required, strconv.Quote(k.Name))
			}
			switch k.Type {
			case "duration":
				imports["time"] = true
			case "url":
				imports["net/url"] = true
			}
		}
		data["RequiredNames"] = required
		data["Imports"] = sortedKeys(imports)
		data["Invalid"] = nil
		for _, k := range keys {
			if k.Type != "string" && k.Type != "secret" {
				data["Invalid"] = k
				break
			}
		}
		if err := renderAll(p, data, [][2]string{
			{file, "config/config.go"},
			{dir + "/config_test.go", "config/config_test.go"},
		}); err != nil {
			return err
		}
		if err := addProvider(ctx, p, dir, "Providers", "NewConfig"); err != nil {
			return err
		}
	default:
		return err
	}
	return envExample(ctx, p, proj, module, keys)
}

// planned returns a file's content as the plan will leave it.
func planned(ctx *Context, p *Plan, rel string) ([]byte, error) {
	for i := len(p.Ops) - 1; i >= 0; i-- {
		if p.Ops[i].Path == rel {
			return p.Ops[i].Content, nil
		}
	}
	return readFile(ctx.Root, rel)
}

// envExample appends the keys missing from <project>/.env.example.
func envExample(ctx *Context, p *Plan, proj *workspace.Project, module string, keys []configKey) error {
	file := proj.Rel + "/.env.example"
	src, err := planned(ctx, p, file)
	if err != nil && !exists(ctx.Root, file) {
		src = []byte("# Settings for " + proj.Name + ". Copy to .env (not committed); the process\n# environment overrides it.\n")
	} else if err != nil {
		return err
	}
	var block bytes.Buffer
	for _, k := range keys {
		if regexp.MustCompile(`(?m)^\s*(export\s+)?` + regexp.QuoteMeta(k.Env) + `\s*=`).Match(src) {
			continue
		}
		if block.Len() == 0 {
			fmt.Fprintf(&block, "\n# %s module\n", module)
		}
		note := ""
		if k.Required {
			note = " # required"
		}
		fmt.Fprintf(&block, "%s=%s%s\n", k.Env, k.Raw, note)
	}
	if block.Len() == 0 {
		return nil
	}
	out := append(bytes.TrimRight(src, "\n"), '\n')
	p.update(file, append(out, block.Bytes()...))
	return nil
}

// AddConfigKeys adds keys to a config.go written by `garmi g config`: a
// field in `type Config struct`, an entry in the Config literal of
// NewConfig, and required names in its Require call. It fails if the file
// does not have that shape or a key is already there.
func AddConfigKeys(src []byte, keys []configKey) ([]byte, error) {
	if len(keys) == 0 {
		return src, nil
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "config.go", src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	var st *ast.StructType
	var lit *ast.CompositeLit
	var req *ast.CallExpr
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.TypeSpec:
			if s, ok := x.Type.(*ast.StructType); ok && x.Name.Name == "Config" {
				st = s
			}
		case *ast.FuncDecl:
			if x.Name.Name != "NewConfig" || x.Body == nil {
				return false
			}
			ast.Inspect(x.Body, func(n ast.Node) bool {
				switch y := n.(type) {
				case *ast.CompositeLit:
					if id, ok := y.Type.(*ast.Ident); ok && id.Name == "Config" {
						lit = y
					}
				case *ast.CallExpr:
					if sel, ok := y.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Require" {
						req = y
					}
				}
				return true
			})
			return false
		}
		return true
	})
	var missing []string
	if st == nil {
		missing = append(missing, "`type Config struct`")
	}
	if lit == nil {
		missing = append(missing, "a `Config{...}` literal in NewConfig")
	}
	if req == nil {
		missing = append(missing, "a `config.NewReader(...).Require(...)` call in NewConfig")
	}
	if len(missing) > 0 {
		var lines []string
		for _, k := range keys {
			lines = append(lines, fmt.Sprintf("%s %s  // %s: r.%s(%q, %s)", k.Field, k.GoType, k.Env, k.Getter, k.Name, k.Default))
		}
		return nil, fmt.Errorf("not the shape `garmi g config` writes (no %s); add the keys by hand:\n  %s", strings.Join(missing, ", "), strings.Join(lines, "\n  "))
	}
	for _, fl := range st.Fields.List {
		for _, n := range fl.Names {
			for _, k := range keys {
				if n.Name == k.Field {
					return nil, fmt.Errorf("Config already has a field %s (key %s)", k.Field, k.Name)
				}
			}
		}
	}
	for _, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if call, ok := kv.Value.(*ast.CallExpr); ok && len(call.Args) > 0 {
				if bl, ok := call.Args[0].(*ast.BasicLit); ok {
					for _, k := range keys {
						if bl.Value == strconv.Quote(k.Name) {
							return nil, fmt.Errorf("NewConfig already reads %s", k.Name)
						}
					}
				}
			}
		}
	}

	type insert struct {
		at   int
		text string
	}
	off := func(p token.Pos) int { return fset.Position(p).Offset }
	var fields, entries, names []string
	for _, k := range keys {
		req := ""
		if k.Required {
			req = " (required)"
			names = append(names, strconv.Quote(k.Name))
		}
		fields = append(fields, fmt.Sprintf("\t// %s is read from %s%s.\n\t%s %s\n", k.Field, k.Env, req, k.Field, k.GoType))
		entries = append(entries, fmt.Sprintf("\t\t%s: r.%s(%q, %s),\n", k.Field, k.Getter, k.Name, k.Default))
	}
	ins := []insert{
		{off(st.Fields.Closing), "\n" + strings.Join(fields, "")},
		{off(lit.Rbrace), "\n" + strings.Join(entries, "")},
	}
	if len(names) > 0 {
		if len(req.Args) == 0 {
			ins = append(ins, insert{off(req.Lparen) + 1, strings.Join(names, ", ")})
		} else {
			ins = append(ins, insert{off(req.Args[len(req.Args)-1].End()), ", " + strings.Join(names, ", ")})
		}
	}
	sort.Slice(ins, func(i, j int) bool { return ins[i].at > ins[j].at })
	out := slices.Clone(src)
	for _, in := range ins {
		out = append(out[:in.at], append([]byte(in.text), out[in.at:]...)...)
	}
	for _, k := range keys {
		switch k.Type {
		case "duration":
			if out, err = addImport(out, "time"); err != nil {
				return nil, err
			}
		case "url":
			if out, err = addImport(out, "net/url"); err != nil {
				return nil, err
			}
		}
	}
	return format.Source(out)
}

// addConfigTestEnv adds the keys to the validConfigEnv map of a generated
// config_test.go. It reports false if the file has no such map.
func addConfigTestEnv(src []byte, keys []configKey) ([]byte, bool) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "config_test.go", src, parser.ParseComments)
	if err != nil {
		return nil, false
	}
	var lit *ast.CompositeLit
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			for i, n := range vs.Names {
				if n.Name == "validConfigEnv" && i < len(vs.Values) {
					lit, _ = vs.Values[i].(*ast.CompositeLit)
				}
			}
		}
	}
	if lit == nil {
		return nil, false
	}
	var b strings.Builder
	b.WriteString("\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "\t%q: %q,\n", k.Env, k.Example)
	}
	at := fset.Position(lit.Rbrace).Offset
	out := append(slices.Clone(src[:at]), append([]byte(b.String()), src[at:]...)...)
	out, err = format.Source(out)
	return out, err == nil
}
