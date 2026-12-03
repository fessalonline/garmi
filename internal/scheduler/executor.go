// Package scheduler builds a DAG of (project, task) nodes and executes it in
// topological order with bounded parallelism and a content-addressed cache.
package scheduler

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fessalonline/garmi/internal/workspace"
)

// Task is one (project, task) pair with its resolved configuration.
type Task struct {
	Project       *workspace.Project
	Name          string
	Config        workspace.TaskConfig
	WorkspaceRoot string
	// GlobalInputs are garmi.yaml globalInputs (workspace-relative globs).
	GlobalInputs []string
	// DepProjects are the transitive project dependencies; their sources are
	// part of the cache key.
	DepProjects []*workspace.Project
}

// ID returns "project:task".
func (t *Task) ID() string { return t.Project.Name + ":" + t.Name }

// Option returns a string executor option or def.
func (t *Task) Option(name, def string) string {
	if v, ok := t.Config.Options[name]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return def
}

// BoolOption returns a boolean executor option or def.
func (t *Task) BoolOption(name string, def bool) bool {
	if v, ok := t.Config.Options[name].(bool); ok {
		return v
	}
	return def
}

// StringsOption returns a list executor option or def.
func (t *Task) StringsOption(name string, def []string) []string {
	raw, ok := t.Config.Options[name].([]any)
	if !ok {
		return def
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		out = append(out, fmt.Sprint(v))
	}
	return out
}

// Invocation describes what an executor will do. It is part of the cache
// key, so it must be deterministic for identical inputs.
type Invocation struct {
	// Command and Args are the program and arguments (or an in-process
	// description for executors that do not shell out).
	Command string
	Args    []string
	// Dir is the working directory relative to the workspace root.
	Dir string
	// Extra is additional key material (e.g. tool versions).
	Extra []string
}

// String renders the invocation for logs.
func (i Invocation) String() string {
	return strings.TrimSpace(i.Command + " " + strings.Join(i.Args, " "))
}

// AbsDir returns the invocation directory as an absolute path.
func (i Invocation) AbsDir(t *Task) string {
	return filepath.Join(t.WorkspaceRoot, filepath.FromSlash(i.Dir))
}

// Executor runs one kind of task.
type Executor interface {
	// Name is the executor name used in project.yaml (e.g. "go-build").
	Name() string
	// Prepare validates options and describes the work without doing it.
	Prepare(ctx context.Context, t *Task) (Invocation, error)
	// Execute performs the work, writing human-readable output to out.
	Execute(ctx context.Context, t *Task, inv Invocation, out io.Writer) error
}

// Registry maps executor names to executors.
type Registry struct {
	m map[string]Executor
}

// NewRegistry returns a registry containing execs.
func NewRegistry(execs ...Executor) *Registry {
	r := &Registry{m: map[string]Executor{}}
	for _, e := range execs {
		r.Register(e)
	}
	return r
}

// Register adds or replaces an executor.
func (r *Registry) Register(e Executor) { r.m[e.Name()] = e }

// Names returns registered executor names, sorted.
func (r *Registry) Names() []string {
	out := make([]string, 0, len(r.m))
	for n := range r.m {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Get returns the named executor.
func (r *Registry) Get(name string) (Executor, error) {
	if name == "" {
		return nil, fmt.Errorf("task has no executor; set `executor:` in project.yaml or targetDefaults")
	}
	e, ok := r.m[name]
	if !ok {
		return nil, fmt.Errorf("unknown executor %q (available: %s)", name, strings.Join(r.Names(), ", "))
	}
	return e, nil
}
