package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// EdgeSource says where a dependency edge came from.
type EdgeSource string

// Edge sources.
const (
	SourceDeclared    EdgeSource = "project.yaml"
	SourceGoImport    EdgeSource = "go-import"
	SourceGoMod       EdgeSource = "go-mod"
	SourcePackageJSON EdgeSource = "package.json"
)

// Edge is a dependency: From depends on To.
type Edge struct {
	From   string     `json:"from"`
	To     string     `json:"to"`
	Source EdgeSource `json:"source"`
	// Reason is a human-readable justification, e.g. the importing package.
	Reason string `json:"reason,omitempty"`
}

// CycleError reports a dependency cycle.
type CycleError struct {
	Path []string
}

func (e *CycleError) Error() string {
	return "dependency cycle: " + strings.Join(e.Path, " -> ")
}

// Graph is the project dependency DAG built from project.yaml declarations.
type Graph struct {
	nodes []string
	deps  map[string][]string
	rdeps map[string][]string
	edges []Edge
}

// NewGraph builds the graph from declared dependencies. It fails with a
// *CycleError naming the cycle if the declarations are cyclic.
func NewGraph(ws *Workspace) (*Graph, error) {
	var edges []Edge
	for _, p := range ws.Projects {
		for _, d := range p.Config.Dependencies {
			edges = append(edges, Edge{From: p.Name, To: d, Source: SourceDeclared})
		}
	}
	return BuildGraph(ws.Names(), edges)
}

// BuildGraph builds a graph from nodes and edges, rejecting cycles.
func BuildGraph(nodes []string, edges []Edge) (*Graph, error) {
	g := &Graph{nodes: slices.Clone(nodes), deps: map[string][]string{}, rdeps: map[string][]string{}}
	sort.Strings(g.nodes)
	known := map[string]bool{}
	for _, n := range g.nodes {
		known[n] = true
	}
	for _, e := range edges {
		if !known[e.From] || !known[e.To] {
			return nil, fmt.Errorf("edge %s -> %s references an unknown project", e.From, e.To)
		}
		if !slices.Contains(g.deps[e.From], e.To) {
			g.deps[e.From] = append(g.deps[e.From], e.To)
			g.rdeps[e.To] = append(g.rdeps[e.To], e.From)
		}
		g.edges = append(g.edges, e)
	}
	for _, m := range []map[string][]string{g.deps, g.rdeps} {
		for k := range m {
			sort.Strings(m[k])
		}
	}
	if c := g.findCycle(); c != nil {
		return nil, &CycleError{Path: c}
	}
	return g, nil
}

func (g *Graph) findCycle() []string {
	state := map[string]int{}
	var path []string
	var visit func(n string) []string
	visit = func(n string) []string {
		switch state[n] {
		case 2:
			return nil
		case 1:
			i := slices.Index(path, n)
			return append(slices.Clone(path[i:]), n)
		}
		state[n] = 1
		path = append(path, n)
		for _, d := range g.deps[n] {
			if c := visit(d); c != nil {
				return c
			}
		}
		path = path[:len(path)-1]
		state[n] = 2
		return nil
	}
	for _, n := range g.nodes {
		if c := visit(n); c != nil {
			return c
		}
	}
	return nil
}

// Nodes returns all project names, sorted.
func (g *Graph) Nodes() []string { return slices.Clone(g.nodes) }

// Edges returns the edges the graph was built from.
func (g *Graph) Edges() []Edge { return slices.Clone(g.edges) }

// Deps returns the direct dependencies of n.
func (g *Graph) Deps(n string) []string { return slices.Clone(g.deps[n]) }

// Dependents returns the projects that directly depend on n.
func (g *Graph) Dependents(n string) []string { return slices.Clone(g.rdeps[n]) }

// TransitiveDeps returns every project n depends on, directly or not, sorted.
func (g *Graph) TransitiveDeps(n string) []string { return closure(g.deps, n) }

// TransitiveDependents returns every project that depends on n, sorted.
func (g *Graph) TransitiveDependents(n string) []string { return closure(g.rdeps, n) }

func closure(adj map[string][]string, start string) []string {
	seen := map[string]bool{}
	stack := slices.Clone(adj[start])
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[n] {
			continue
		}
		seen[n] = true
		stack = append(stack, adj[n]...)
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// TopoOrder returns projects with dependencies before dependents; ties are
// broken by name so the order is deterministic.
func (g *Graph) TopoOrder() []string {
	indeg := map[string]int{}
	for _, n := range g.nodes {
		indeg[n] = len(g.deps[n])
	}
	var ready, out []string
	for _, n := range g.nodes {
		if indeg[n] == 0 {
			ready = append(ready, n)
		}
	}
	for len(ready) > 0 {
		sort.Strings(ready)
		n := ready[0]
		ready = ready[1:]
		out = append(out, n)
		for _, r := range g.rdeps[n] {
			indeg[r]--
			if indeg[r] == 0 {
				ready = append(ready, r)
			}
		}
	}
	return out
}

// DOT renders the graph in Graphviz format.
func (g *Graph) DOT() string {
	var b strings.Builder
	b.WriteString("digraph garmi {\n  rankdir=LR;\n  node [shape=box];\n")
	for _, n := range g.nodes {
		fmt.Fprintf(&b, "  %q;\n", n)
	}
	for _, n := range g.nodes {
		for _, d := range g.deps[n] {
			fmt.Fprintf(&b, "  %q -> %q;\n", n, d)
		}
	}
	b.WriteString("}\n")
	return b.String()
}

// GraphJSON is the JSON form of the graph.
type GraphJSON struct {
	Nodes        []string            `json:"nodes"`
	Dependencies map[string][]string `json:"dependencies"`
}

// JSON renders the graph as indented JSON.
func (g *Graph) JSON() ([]byte, error) {
	deps := map[string][]string{}
	for _, n := range g.nodes {
		deps[n] = append([]string{}, g.deps[n]...)
	}
	return json.MarshalIndent(GraphJSON{Nodes: g.nodes, Dependencies: deps}, "", "  ")
}

// ASCII renders each project with its dependency tree.
func (g *Graph) ASCII() string {
	var b strings.Builder
	for _, n := range g.nodes {
		b.WriteString(n + "\n")
		g.asciiTree(&b, n, "", map[string]bool{n: true})
	}
	return b.String()
}

func (g *Graph) asciiTree(b *strings.Builder, n, prefix string, onPath map[string]bool) {
	deps := g.deps[n]
	for i, d := range deps {
		branch, next := "├── ", "│   "
		if i == len(deps)-1 {
			branch, next = "└── ", "    "
		}
		b.WriteString(prefix + branch + d + "\n")
		if !onPath[d] {
			onPath[d] = true
			g.asciiTree(b, d, prefix+next, onPath)
			delete(onPath, d)
		}
	}
}

// Analyzer infers dependency edges from source (imports, go.mod, package.json).
type Analyzer interface {
	Analyze(ctx context.Context, ws *Workspace) ([]Edge, error)
}

// CommandRunner runs a command in dir and returns its stdout.
type CommandRunner func(ctx context.Context, dir, name string, args ...string) ([]byte, error)

// ExecRunner runs commands with os/exec.
func ExecRunner(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("%s %s (in %s): %w: %s", name, strings.Join(args, " "), dir, err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// ToolAnalyzer infers edges with the Go toolchain and package.json files:
//   - `go list -m -json all` maps workspace module paths to directories,
//   - `go mod graph` adds go.mod requirement edges between workspace modules,
//   - `go list -e -deps -json ./...` (per project) adds direct import edges,
//   - package.json dependencies naming another project's package add edges.
type ToolAnalyzer struct {
	Run CommandRunner
}

type goModule struct {
	Path string
	Dir  string
	Main bool
}

type goPackage struct {
	ImportPath string
	Module     *goModule
	Imports    []string
	DepOnly    bool
}

// Analyze implements Analyzer.
func (a ToolAnalyzer) Analyze(ctx context.Context, ws *Workspace) ([]Edge, error) {
	run := a.Run
	if run == nil {
		run = ExecRunner
	}
	modToProject := map[string]string{}
	hasGo := false
	for _, p := range ws.Projects {
		if p.GoModule != "" {
			hasGo = true
		}
	}
	var edges []Edge
	if hasGo {
		out, err := run(ctx, ws.Root, "go", "list", "-m", "-json", "all")
		if err != nil {
			return nil, err
		}
		mods, err := decodeStream[goModule](out)
		if err != nil {
			return nil, fmt.Errorf("go list -m: %w", err)
		}
		for _, m := range mods {
			if !m.Main || m.Dir == "" {
				continue
			}
			for _, p := range ws.Projects {
				if samePath(p.Dir, m.Dir) {
					modToProject[m.Path] = p.Name
				}
			}
		}

		out, err = run(ctx, ws.Root, "go", "mod", "graph")
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) != 2 {
				continue
			}
			from, to := modToProject[stripVersion(f[0])], modToProject[stripVersion(f[1])]
			if from != "" && to != "" && from != to {
				edges = append(edges, Edge{From: from, To: to, Source: SourceGoMod, Reason: fmt.Sprintf("go.mod of %s requires %s", stripVersion(f[0]), stripVersion(f[1]))})
			}
		}

		for _, p := range ws.Projects {
			if p.GoModule == "" {
				continue
			}
			out, err := run(ctx, p.Dir, "go", "list", "-e", "-deps", "-json", "./...")
			if err != nil {
				return nil, err
			}
			pkgs, err := decodeStream[goPackage](out)
			if err != nil {
				return nil, fmt.Errorf("go list -deps in %s: %w", p.Rel, err)
			}
			pkgMod := map[string]string{}
			for _, pk := range pkgs {
				if pk.Module != nil {
					pkgMod[pk.ImportPath] = pk.Module.Path
				}
			}
			for _, pk := range pkgs {
				if pk.Module == nil || pk.Module.Path != p.GoModule {
					continue
				}
				for _, imp := range pk.Imports {
					to := modToProject[pkgMod[imp]]
					if to != "" && to != p.Name {
						edges = append(edges, Edge{From: p.Name, To: to, Source: SourceGoImport, Reason: fmt.Sprintf("package %s imports %s", pk.ImportPath, imp)})
					}
				}
			}
		}
	}

	byPkgName := map[string]string{}
	for _, p := range ws.Projects {
		if p.PackageName != "" {
			byPkgName[p.PackageName] = p.Name
		}
	}
	for _, p := range ws.Projects {
		if p.PackageName == "" {
			continue
		}
		pj, err := ReadPackageJSON(filepath.Join(p.Dir, "package.json"))
		if err != nil {
			return nil, err
		}
		for _, deps := range []map[string]string{pj.Dependencies, pj.DevDependencies, pj.PeerDependencies, pj.OptionalDependencies} {
			for name := range deps {
				if to, ok := byPkgName[name]; ok && to != p.Name {
					edges = append(edges, Edge{From: p.Name, To: to, Source: SourcePackageJSON, Reason: fmt.Sprintf("package.json depends on %s", name)})
				}
			}
		}
	}
	return dedupeEdges(edges), nil
}

func dedupeEdges(edges []Edge) []Edge {
	sort.SliceStable(edges, func(i, j int) bool {
		a, b := edges[i], edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.Reason < b.Reason
	})
	var out []Edge
	for i, e := range edges {
		if i > 0 && edges[i-1].From == e.From && edges[i-1].To == e.To && edges[i-1].Source == e.Source {
			continue // keep the first reason per (from, to, source)
		}
		out = append(out, e)
	}
	return out
}

func decodeStream[T any](data []byte) ([]T, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var out []T
	for {
		var v T
		if err := dec.Decode(&v); err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return nil, err
		}
		out = append(out, v)
	}
}

func stripVersion(s string) string {
	if i := strings.IndexByte(s, '@'); i >= 0 {
		return s[:i]
	}
	return s
}

func samePath(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 == nil && err2 == nil {
		return ra == rb
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// ValidationReport is the result of Validate.
type ValidationReport struct {
	// Undeclared are inferred edges missing from project.yaml dependencies.
	Undeclared []Edge
	// Cycle is non-nil if declared plus inferred edges form a cycle.
	Cycle *CycleError
}

// OK reports whether validation passed.
func (r *ValidationReport) OK() bool { return len(r.Undeclared) == 0 && r.Cycle == nil }

// Err returns a descriptive error when validation failed, else nil.
func (r *ValidationReport) Err() error {
	if r.OK() {
		return nil
	}
	var b strings.Builder
	b.WriteString("graph validation failed:")
	if r.Cycle != nil {
		fmt.Fprintf(&b, "\n  - %s", r.Cycle)
	}
	for _, e := range r.Undeclared {
		fmt.Fprintf(&b, "\n  - %s depends on %s (%s: %s) but %s's project.yaml does not declare it; add %q to its dependencies",
			e.From, e.To, e.Source, e.Reason, e.From, e.To)
	}
	return errors.New(b.String())
}

// Validate builds the declared graph (failing on declared cycles), infers
// edges with the analyzer, and reports inferred edges absent from
// project.yaml as well as cycles in the combined graph.
func Validate(ctx context.Context, ws *Workspace, a Analyzer) (*ValidationReport, error) {
	g, err := NewGraph(ws)
	if err != nil {
		return nil, err
	}
	inferred, err := a.Analyze(ctx, ws)
	if err != nil {
		return nil, err
	}
	rep := &ValidationReport{}
	for _, e := range inferred {
		if !slices.Contains(g.deps[e.From], e.To) {
			if len(rep.Undeclared) == 0 || rep.Undeclared[len(rep.Undeclared)-1].From != e.From || rep.Undeclared[len(rep.Undeclared)-1].To != e.To {
				rep.Undeclared = append(rep.Undeclared, e)
			}
		}
	}
	if _, err := BuildGraph(g.nodes, append(g.Edges(), inferred...)); err != nil {
		var ce *CycleError
		if errors.As(err, &ce) {
			rep.Cycle = ce
		} else {
			return nil, err
		}
	}
	return rep, nil
}
