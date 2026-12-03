package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Affected is a project selected by `garmi affected`, with the reason.
type Affected struct {
	Project string `json:"project"`
	// Changed lists the project's own changed files (direct changes).
	Changed []string `json:"changed,omitempty"`
	// Global is the changed global input that selects every project.
	Global string `json:"global,omitempty"`
	// Via is the dependency chain to a changed project, e.g. ["web", "ui", "shared"].
	Via []string `json:"via,omitempty"`
}

// Reason renders a human-readable explanation.
func (a Affected) Reason() string {
	switch {
	case a.Global != "":
		return fmt.Sprintf("global input %s changed", a.Global)
	case len(a.Changed) > 0:
		files := a.Changed
		more := ""
		if len(files) > 3 {
			files, more = files[:3], fmt.Sprintf(" and %d more", len(a.Changed)-3)
		}
		return fmt.Sprintf("changed files: %s%s", strings.Join(files, ", "), more)
	default:
		return fmt.Sprintf("depends on changed project %s (via %s)", a.Via[len(a.Via)-1], strings.Join(a.Via, " -> "))
	}
}

// ComputeAffected maps changed files (workspace-relative, slash-separated) to
// owning projects, then walks reverse dependency edges to every transitive
// dependent. A changed global input affects all projects.
func ComputeAffected(ws *Workspace, g *Graph, changed []string) []Affected {
	byProject := map[string]*Affected{}
	for _, f := range changed {
		if matchAny(ws.Config.GlobalInputs, f) {
			out := make([]Affected, 0, len(ws.Projects))
			for _, p := range ws.Projects {
				out = append(out, Affected{Project: p.Name, Global: f})
			}
			return out
		}
		if p, ok := ws.OwnerOf(f); ok {
			a := byProject[p.Name]
			if a == nil {
				a = &Affected{Project: p.Name}
				byProject[p.Name] = a
			}
			a.Changed = append(a.Changed, f)
		}
	}
	// BFS over reverse edges from directly changed projects, recording the
	// first path found (shortest, deterministic by name order).
	var queue []string
	for _, n := range g.Nodes() {
		if byProject[n] != nil {
			queue = append(queue, n)
		}
	}
	parent := map[string]string{}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, dep := range g.Dependents(n) {
			if byProject[dep] != nil {
				continue
			}
			parent[dep] = n
			chain := []string{dep}
			for c := n; ; c = parent[c] {
				chain = append(chain, c)
				if _, ok := parent[c]; !ok {
					break
				}
			}
			byProject[dep] = &Affected{Project: dep, Via: chain}
			queue = append(queue, dep)
		}
	}
	out := make([]Affected, 0, len(byProject))
	for _, a := range byProject {
		sort.Strings(a.Changed)
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Project < out[j].Project })
	return out
}

// GitChanges lists files changed since the merge base of base and HEAD
// (committed, staged, unstaged and untracked), relative to the workspace
// root. Files outside the workspace are dropped.
func GitChanges(ctx context.Context, run CommandRunner, wsRoot, base string) ([]string, error) {
	if run == nil {
		run = ExecRunner
	}
	top, err := run(ctx, wsRoot, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("affected needs a git repository: %w", err)
	}
	gitRoot := strings.TrimSpace(string(top))
	mb, err := run(ctx, gitRoot, "git", "merge-base", base, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("cannot find merge base of %q and HEAD (does the ref exist?): %w", base, err)
	}
	diff, err := run(ctx, gitRoot, "git", "diff", "--name-only", strings.TrimSpace(string(mb)))
	if err != nil {
		return nil, err
	}
	untracked, err := run(ctx, gitRoot, "git", "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, line := range strings.Split(string(diff)+"\n"+string(untracked), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		abs := filepath.Join(gitRoot, filepath.FromSlash(line))
		rel, err := filepath.Rel(wsRoot, abs)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		rel = filepath.ToSlash(rel)
		if !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out, nil
}
