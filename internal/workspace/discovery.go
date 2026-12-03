package workspace

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Project is a discovered project.
type Project struct {
	Name string
	// Dir is the absolute project directory.
	Dir string
	// Rel is Dir relative to the workspace root, slash-separated.
	Rel    string
	Config *ProjectConfig
	// GoModule is the module path from the project's go.mod, if any.
	GoModule string
	// InGoWork reports whether go.work lists the project's module.
	InGoWork bool
	// PackageName is the "name" from the project's package.json, if any.
	PackageName string
}

// Workspace is a loaded Garmi workspace.
type Workspace struct {
	Root     string
	Config   *Config
	Projects []*Project // sorted by name
	// GoWorkUse lists go.work use directives, relative to Root, slash-separated.
	GoWorkUse []string

	byName map[string]*Project
}

// Project returns the named project.
func (w *Workspace) Project(name string) (*Project, bool) {
	p, ok := w.byName[name]
	return p, ok
}

// MustProject returns the named project or an error listing valid names.
func (w *Workspace) MustProject(name string) (*Project, error) {
	if p, ok := w.byName[name]; ok {
		return p, nil
	}
	return nil, fmt.Errorf("unknown project %q (projects: %s)", name, strings.Join(w.Names(), ", "))
}

// Names returns all project names, sorted.
func (w *Workspace) Names() []string {
	out := make([]string, len(w.Projects))
	for i, p := range w.Projects {
		out[i] = p.Name
	}
	return out
}

// OwnerOf returns the project whose directory contains rel (a slash path
// relative to Root), choosing the deepest match.
func (w *Workspace) OwnerOf(rel string) (*Project, bool) {
	var best *Project
	for _, p := range w.Projects {
		if rel == p.Rel || strings.HasPrefix(rel, p.Rel+"/") {
			if best == nil || len(p.Rel) > len(best.Rel) {
				best = p
			}
		}
	}
	return best, best != nil
}

// Find walks up from start to the directory containing garmi.yaml.
func Find(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, WorkspaceFile)); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ErrNoWorkspace
		}
		dir = parent
	}
}

// Load reads garmi.yaml, go.work and every project.yaml under root.
func Load(root string) (*Workspace, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	cfg, err := LoadConfig(filepath.Join(root, WorkspaceFile))
	if err != nil {
		return nil, err
	}
	ws := &Workspace{Root: root, Config: cfg, byName: map[string]*Project{}}
	if ws.GoWorkUse, err = ParseGoWork(filepath.Join(root, GoWorkFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	dirs, err := discoverDirs(root, cfg.Discovery, ws.GoWorkUse)
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, rel := range dirs {
		dir := filepath.Join(root, filepath.FromSlash(rel))
		pc, err := LoadProject(filepath.Join(dir, ProjectFile))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if prev, dup := ws.byName[pc.Name]; dup {
			errs = append(errs, fmt.Errorf("project name %q is used by both %s and %s", pc.Name, prev.Rel, rel))
			continue
		}
		p := &Project{Name: pc.Name, Dir: dir, Rel: rel, Config: pc}
		p.GoModule, _ = ParseModulePath(filepath.Join(dir, "go.mod"))
		for _, u := range ws.GoWorkUse {
			if u == rel {
				p.InGoWork = true
			}
		}
		p.PackageName = packageJSONName(filepath.Join(dir, "package.json"))
		ws.byName[p.Name] = p
		ws.Projects = append(ws.Projects, p)
	}
	sort.Slice(ws.Projects, func(i, j int) bool { return ws.Projects[i].Name < ws.Projects[j].Name })
	for _, p := range ws.Projects {
		for _, d := range p.Config.Dependencies {
			if _, ok := ws.byName[d]; !ok {
				errs = append(errs, fmt.Errorf("%s/%s: dependency %q is not a project in this workspace", p.Rel, ProjectFile, d))
			}
		}
		if p.GoModule != "" && !p.InGoWork && len(ws.GoWorkUse) > 0 {
			errs = append(errs, fmt.Errorf("%s: has a go.mod but is not listed in go.work (go.work is the source of truth for Go module membership); add `use ./%s`", p.Rel, p.Rel))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return ws, nil
}

// discoverDirs returns project directories (relative, slash-separated) that
// contain project.yaml and match a discovery glob or a go.work use directive.
func discoverDirs(root string, globs, goWork []string) ([]string, error) {
	found := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if rel != "." && skipDir(d.Name()) {
			return filepath.SkipDir
		}
		if rel == "." {
			return nil
		}
		if matchAny(globs, rel) {
			if _, err := os.Stat(filepath.Join(p, ProjectFile)); err == nil {
				found[rel] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, u := range goWork {
		if u == "." || strings.HasPrefix(u, "../") {
			continue // outside the workspace: an external module
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(u), ProjectFile)); err == nil {
			found[u] = true
		}
	}
	out := make([]string, 0, len(found))
	for d := range found {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

// ParseGoWork returns the use directives of a go.work file, cleaned and
// slash-separated.
func ParseGoWork(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var uses []string
	inBlock := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(stripComment(sc.Text()))
		switch {
		case inBlock && line == ")":
			inBlock = false
		case inBlock && line != "":
			uses = append(uses, cleanUse(line))
		case line == "use (":
			inBlock = true
		case strings.HasPrefix(line, "use "):
			uses = append(uses, cleanUse(strings.TrimPrefix(line, "use ")))
		}
	}
	return uses, sc.Err()
}

func cleanUse(s string) string {
	s = strings.Trim(strings.TrimSpace(s), `"`)
	return filepath.ToSlash(filepath.Clean(s))
}

func stripComment(s string) string {
	if i := strings.Index(s, "//"); i >= 0 {
		return s[:i]
	}
	return s
}

// ParseModulePath returns the module path declared in a go.mod file.
func ParseModulePath(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(stripComment(line))
		if m, ok := strings.CutPrefix(line, "module "); ok {
			return strings.Trim(strings.TrimSpace(m), `"`), nil
		}
	}
	return "", fmt.Errorf("%s: no module directive", path)
}

// PackageJSON is the subset of package.json used for graph edges.
type PackageJSON struct {
	Name                 string            `json:"name"`
	Dependencies         map[string]string `json:"dependencies"`
	DevDependencies      map[string]string `json:"devDependencies"`
	PeerDependencies     map[string]string `json:"peerDependencies"`
	OptionalDependencies map[string]string `json:"optionalDependencies"`
}

// ReadPackageJSON reads a package.json file.
func ReadPackageJSON(path string) (*PackageJSON, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p PackageJSON
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &p, nil
}

func packageJSONName(path string) string {
	p, err := ReadPackageJSON(path)
	if err != nil {
		return ""
	}
	return p.Name
}
