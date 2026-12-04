package generators

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/fessalonline/garmi/internal/graphqlts"
	"github.com/fessalonline/garmi/internal/workspace"
	"github.com/fessalonline/garmi/pkg/gox"
	"github.com/fessalonline/garmi/pkg/yaml"
)

// GqlgenVersion is the gqlgen module version generated GraphQL code needs.
const GqlgenVersion = "v0.17.98"

func init() {
	register(Generator{Name: "graphql", Short: "Add a GraphQL schema (gqlgen): resolver, dataloaders, controller and TypeScript client types", Run: genGraphQL})
	register(Generator{Name: "wasm-component", Short: "Create a TinyGo WASM island (islands/<name>) for interactive pages", Run: genWasmComponent})
}

// ensureTask adds `name: {}` to the tasks of project.yaml when missing. It inserts a line of
// text, so the file's comments and layout are kept.
func ensureTask(ctx *Context, p *Plan, proj *workspace.Project, name string) error {
	file := proj.Rel + "/" + workspace.ProjectFile
	src, err := readFile(ctx.Root, file)
	if err != nil {
		return err
	}
	out, err := addTask(src, name)
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if out != nil {
		p.update(file, out)
	}
	return nil
}

// addTask returns src with `name: {}` added under tasks, or nil when the task exists.
func addTask(src []byte, name string) ([]byte, error) {
	root, err := yaml.Parse(src)
	if err != nil {
		return nil, err
	}
	if root == nil || root.Kind != yaml.MappingNode {
		return nil, errors.New("project.yaml must be a mapping")
	}
	var key, tasks *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "tasks" {
			key, tasks = root.Content[i], root.Content[i+1]
		}
	}
	text := strings.ReplaceAll(string(src), "\r\n", "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	lines := strings.SplitAfter(text, "\n")
	lines = lines[:len(lines)-1] // the empty string after the final newline
	entry := name + ": {}\n"
	switch {
	case tasks == nil:
		return []byte(text + "tasks:\n  " + entry), nil
	case tasks.Kind == yaml.MappingNode && tasks.Style != yaml.FlowStyle && len(tasks.Content) > 0:
		for i := 0; i < len(tasks.Content); i += 2 {
			if tasks.Content[i].Value == name {
				return nil, nil
			}
		}
		line := strings.Repeat(" ", tasks.Content[0].Column-1) + entry
		lines = slices.Insert(lines, tasks.EndLine, line)
	case tasks.Tag == yaml.NullTag || (tasks.Kind == yaml.MappingNode && len(tasks.Content) == 0):
		// "tasks:" or "tasks: {}": replace the line with a block mapping.
		lines[key.Line-1] = "tasks:\n  " + entry
	default:
		for i := 0; i+1 < len(tasks.Content); i += 2 {
			if tasks.Content[i].Value == name {
				return nil, nil
			}
		}
		return nil, fmt.Errorf("line %d: add `%s: {}` to tasks by hand; garmi edits only block-style tasks", key.Line, name)
	}
	return []byte(strings.Join(lines, "")), nil
}

// --- graphql ----------------------------------------------------------------------

func genGraphQL(ctx *Context, o Options) (*Plan, error) {
	if err := validName(o.Name); err != nil {
		return nil, err
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	if proj.GoModule == "" || proj.Config.Kind != "app" {
		return nil, fmt.Errorf("project %s: GraphQL is served by an app with a go.mod", proj.Name)
	}
	entity := Pascal(Singular(Kebab(o.Name)))
	data := map[string]any{
		"Project": proj.Name, "Entity": entity, "EntityLower": Camel(entity),
		"ListField": Camel(Plural(Singular(Kebab(o.Name)))), "ModelImport": proj.GoModule + "/graph/model",
	}
	schema := path.Join(proj.Rel, "graph/schema", Snake(o.Name)+".graphql")
	if exists(ctx.Root, schema) {
		return nil, fmt.Errorf("%s already exists", schema)
	}
	p := &Plan{}
	if err := p.render(schema, "graphql/schema.graphql", data); err != nil {
		return nil, err
	}
	first := !exists(ctx.Root, proj.Rel+"/gqlgen.yml")
	if first {
		for _, f := range [][2]string{
			{"gqlgen.yml", "graphql/gqlgen.yml"},
			{"graph/schema/schema.graphql", "graphql/schema_root.graphql"},
			{"graph/resolver.go", "graphql/resolver.go"},
			{"graph/dataloader.go", "graphql/dataloader.go"},
			{"graph/controller.go", "graphql/controller.go"},
			{"graph/module.go", "graphql/module.go"},
		} {
			if err := p.render(proj.Rel+"/"+f[0], f[1], data); err != nil {
				return nil, err
			}
		}
		if err := ensureTask(ctx, p, proj, "graphql"); err != nil {
			return nil, err
		}
	}
	// Client types for the schema as it will be after this plan.
	srcs := map[string]string{}
	files, _ := workspace.Glob(ctx.Root+"/"+proj.Rel, []string{"graph/schema/*.graphql"})
	for _, f := range files {
		b, _ := readFile(ctx.Root, proj.Rel+"/"+f)
		srcs[f] = string(b)
	}
	for _, op := range p.Ops {
		if strings.HasSuffix(op.Path, ".graphql") {
			srcs[strings.TrimPrefix(op.Path, proj.Rel+"/")] = string(op.Content)
		}
	}
	ts, err := graphqlTypes(srcs)
	if err != nil {
		return nil, err
	}
	p.generated(proj.Rel+"/graph/client/types.ts", []byte(ts))
	if first {
		p.Notes = append(p.Notes,
			fmt.Sprintf("add the gqlgen runtime: (cd %s && go get github.com/99designs/gqlgen@%s)", proj.Rel, GqlgenVersion),
			fmt.Sprintf("generate the executable schema and resolver stubs: garmi run graphql %s", proj.Name),
			fmt.Sprintf("then wire the graph module: garmi g wire --project %s", proj.Name))
	} else {
		p.Notes = append(p.Notes,
			fmt.Sprintf("regenerate: garmi run graphql %s; add a %sByID loader to graph/dataloader.go if resolvers fetch %s by ID", proj.Name, entity, entity))
	}
	return p, nil
}

// --- wasm-component -----------------------------------------------------------------

func genWasmComponent(ctx *Context, o Options) (*Plan, error) {
	name := Camel(o.Name)
	if o.Name == "" || !gox.IsIdentifier(name) {
		return nil, fmt.Errorf("invalid island name %q: it becomes islands/<name> and the `wasm:` frontmatter value, so it must be a Go identifier", o.Name)
	}
	proj, err := resolveProject(ctx.Workspace, o.Project)
	if err != nil {
		return nil, err
	}
	if !exists(ctx.Root, proj.Rel+"/pages") {
		return nil, fmt.Errorf("project %s has no pages/ directory; islands belong to web apps", proj.Name)
	}
	file := proj.Rel + "/islands/" + name + "/main.go"
	if exists(ctx.Root, file) {
		return nil, fmt.Errorf("island %s already exists", file)
	}
	p := &Plan{}
	if err := p.render(file, "wasm/main.go", map[string]any{"Name": name}); err != nil {
		return nil, err
	}
	if err := ensureTask(ctx, p, proj, "wasm"); err != nil {
		return nil, err
	}
	p.Notes = append(p.Notes,
		fmt.Sprintf("use it in a page: frontmatter `wasm: %s` and {{ island \"%s\" .state }}, where state is a JSON-serializable variable", name, name),
		fmt.Sprintf("build with TinyGo: garmi run wasm %s (garmi run serve rebuilds islands on change)", proj.Name))
	return p, nil
}

func graphqlTypes(srcs map[string]string) (string, error) { return graphqlts.Generate(srcs) }
