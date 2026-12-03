// Package workspace loads a Garmi workspace: garmi.yaml, every project.yaml,
// go.work membership, and the project dependency graph.
package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// File names.
const (
	WorkspaceFile = "garmi.yaml"
	ProjectFile   = "project.yaml"
	GoWorkFile    = "go.work"
)

// ErrNoWorkspace is returned when no garmi.yaml is found.
var ErrNoWorkspace = errors.New("no garmi.yaml found in this directory or any parent; run `garmi new <name>` to create a workspace")

// Config is garmi.yaml.
type Config struct {
	Version        int                   `yaml:"version"`
	Discovery      []string              `yaml:"discovery"`
	Cache          CacheConfig           `yaml:"cache"`
	Parallel       Parallel              `yaml:"parallel"`
	GlobalInputs   []string              `yaml:"globalInputs"`
	TargetDefaults map[string]TaskConfig `yaml:"targetDefaults"`
}

// CacheConfig configures the task cache.
type CacheConfig struct {
	Dir    string       `yaml:"dir"`
	Remote RemoteConfig `yaml:"remote"`
}

// RemoteConfig configures an optional remote cache backend.
type RemoteConfig struct {
	Kind string `yaml:"kind"` // s3 | gcs
	URL  string `yaml:"url"`
}

// Parallel is "auto" (runtime.NumCPU()) or a positive integer.
type Parallel int

// UnmarshalYAML accepts "auto" or a positive integer.
func (p *Parallel) UnmarshalYAML(n *yaml.Node) error {
	if n.Value == "auto" || n.Value == "" {
		*p = 0
		return nil
	}
	v, err := strconv.Atoi(n.Value)
	if err != nil || v < 1 {
		return fmt.Errorf("line %d: parallel must be \"auto\" or a positive integer, got %q", n.Line, n.Value)
	}
	*p = Parallel(v)
	return nil
}

// Workers returns the effective parallelism.
func (p Parallel) Workers() int {
	if p <= 0 {
		return runtime.NumCPU()
	}
	return int(p)
}

// TaskConfig configures one task. In project.yaml, unset fields inherit from
// garmi.yaml targetDefaults for the same task name.
type TaskConfig struct {
	Executor string `yaml:"executor"`
	// Options are executor-specific.
	Options map[string]any `yaml:"options"`
	// Inputs are globs relative to the project root that feed the cache key.
	Inputs []string `yaml:"inputs"`
	// Outputs are globs relative to the project root that are cached.
	Outputs []string `yaml:"outputs"`
	// DependsOn lists tasks that must run first: "build" (same project) or
	// "^build" (the build task of every project dependency).
	DependsOn []string `yaml:"dependsOn"`
	// Env lists extra environment variables hashed into the cache key.
	Env []string `yaml:"env"`
	// Cache disables caching when false. Defaults to true.
	Cache *bool `yaml:"cache"`
}

// Cacheable reports whether the task may be cached.
func (t TaskConfig) Cacheable() bool { return t.Cache == nil || *t.Cache }

// ProjectConfig is project.yaml.
type ProjectConfig struct {
	Name         string                `yaml:"name"`
	Kind         string                `yaml:"kind"` // app | lib
	Dependencies []string              `yaml:"dependencies"`
	Tasks        map[string]TaskConfig `yaml:"tasks"`
	Env          []string              `yaml:"env"`
	// Tags are free-form labels used by `garmi list`.
	Tags []string `yaml:"tags"`
}

var (
	nameRE     = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	taskNameRE = regexp.MustCompile(`^[a-z][a-z0-9:-]*$`)
	envRE      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// LoadConfig reads and validates garmi.yaml at path.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := strictUnmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

// Validate checks garmi.yaml and fills defaults.
func (c *Config) Validate() error {
	var errs []error
	if c.Version != 1 {
		errs = append(errs, fmt.Errorf("version must be 1, got %d", c.Version))
	}
	if len(c.Discovery) == 0 {
		c.Discovery = []string{"apps/*", "libs/*"}
	}
	if c.Cache.Dir == "" {
		c.Cache.Dir = ".garmi/cache"
	}
	if k := c.Cache.Remote.Kind; k != "" && k != "s3" && k != "gcs" {
		errs = append(errs, fmt.Errorf("cache.remote.kind must be s3 or gcs, got %q", k))
	}
	for name, t := range c.TargetDefaults {
		if !taskNameRE.MatchString(name) {
			errs = append(errs, fmt.Errorf("targetDefaults: invalid task name %q", name))
		}
		errs = append(errs, validateTask("targetDefaults."+name, t)...)
	}
	return errors.Join(errs...)
}

// LoadProject reads and validates a project.yaml.
func LoadProject(path string) (*ProjectConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p ProjectConfig
	if err := strictUnmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &p, nil
}

// Validate checks a project.yaml in isolation (cross-project checks happen
// when the workspace is loaded).
func (p *ProjectConfig) Validate() error {
	var errs []error
	if !nameRE.MatchString(p.Name) {
		errs = append(errs, fmt.Errorf("name must match %s, got %q", nameRE, p.Name))
	}
	switch p.Kind {
	case "":
		p.Kind = "lib"
	case "app", "lib":
	default:
		errs = append(errs, fmt.Errorf("kind must be app or lib, got %q", p.Kind))
	}
	seen := map[string]bool{}
	for _, d := range p.Dependencies {
		if d == p.Name {
			errs = append(errs, fmt.Errorf("project %q depends on itself", p.Name))
		}
		if seen[d] {
			errs = append(errs, fmt.Errorf("dependency %q listed twice", d))
		}
		seen[d] = true
	}
	for name, t := range p.Tasks {
		if !taskNameRE.MatchString(name) {
			errs = append(errs, fmt.Errorf("invalid task name %q", name))
		}
		errs = append(errs, validateTask("tasks."+name, t)...)
	}
	for _, e := range p.Env {
		if !envRE.MatchString(e) {
			errs = append(errs, fmt.Errorf("env: invalid variable name %q", e))
		}
	}
	return errors.Join(errs...)
}

func validateTask(where string, t TaskConfig) []error {
	var errs []error
	for _, d := range t.DependsOn {
		if !taskNameRE.MatchString(strings.TrimPrefix(d, "^")) {
			errs = append(errs, fmt.Errorf("%s.dependsOn: invalid task reference %q", where, d))
		}
	}
	for _, e := range t.Env {
		if !envRE.MatchString(e) {
			errs = append(errs, fmt.Errorf("%s.env: invalid variable name %q", where, e))
		}
	}
	for _, g := range append(slices.Clone(t.Inputs), t.Outputs...) {
		if strings.HasPrefix(g, "/") || slices.Contains(strings.Split(g, "/"), "..") {
			errs = append(errs, fmt.Errorf("%s: glob %q must stay inside the project", where, g))
		}
	}
	return errs
}

// ResolveTask merges a project's task with targetDefaults. ok is false when
// the project does not declare the task; only declared tasks exist.
func (c *Config) ResolveTask(p *ProjectConfig, name string) (TaskConfig, bool) {
	t, ok := p.Tasks[name]
	if !ok {
		return TaskConfig{}, false
	}
	d := c.TargetDefaults[name]
	if t.Executor == "" {
		t.Executor = d.Executor
	}
	if t.Options == nil {
		t.Options = d.Options
	} else if d.Options != nil {
		merged := map[string]any{}
		for k, v := range d.Options {
			merged[k] = v
		}
		for k, v := range t.Options {
			merged[k] = v
		}
		t.Options = merged
	}
	if t.Inputs == nil {
		t.Inputs = d.Inputs
	}
	if t.Outputs == nil {
		t.Outputs = d.Outputs
	}
	if t.DependsOn == nil {
		t.DependsOn = d.DependsOn
	}
	if t.Cache == nil {
		t.Cache = d.Cache
	}
	t.Env = mergeSorted(d.Env, t.Env, p.Env)
	return t, true
}

func mergeSorted(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	sort.Strings(out)
	return slices.Compact(out)
}

func strictUnmarshal(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}
