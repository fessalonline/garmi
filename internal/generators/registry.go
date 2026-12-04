// Package generators implements `garmi generate` (alias `garmi g`). Every
// generator turns options into a Plan of file operations; Apply writes the
// plan (or prints it with --dry-run) and refuses to overwrite files that
// differ from what it would write unless forced.
package generators

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/fessalonline/garmi/internal/templates"
	"github.com/fessalonline/garmi/internal/workspace"
)

// GoVersion is written into generated go.mod and go.work files.
const GoVersion = "1.26.0"

// GarmiModule is the framework's module path.
const GarmiModule = "github.com/fessalonline/garmi"

// Context is the environment a generator runs in.
type Context struct {
	// Root is the workspace root (for "workspace", the directory to create).
	Root string
	// Workspace is the loaded workspace; nil for the "workspace" generator.
	Workspace *workspace.Workspace
	// Now is the clock (migrations use it for timestamps).
	Now func() time.Time
}

// Options are the union of every generator's options.
type Options struct {
	Name           string
	Project        string
	Module         string
	Engine         string // repository engine: sqlc | ent | gorm
	Kind           string // app kind: api | web
	WithRepository bool
	AITargets      []string
	GarmiPath      string
	ModulePath     string   // go module path for new apps
	Web            string   // mobile-app: web app whose pages and globals are shared
	AppID          string   // mobile-app: application / bundle ID
	From           string   // migrate: nestjs | express | nextjs
	Source         string   // migrate: source directory
	Bridge         string   // interop-flutter: bridge kind (ffi)
	Template       string   // middleware: basic | guard | recover
	Keys           []string // config: NAME:type[=default]
	Port           string   // adapter: the port interface it implements
	HTTP           bool     // adapter: HTTP transport configured from the module's Config
	Replace        bool     // adapter: replace the module's current provider of the port
	Explain        bool     // wire: explain every entry of inferred modules
	Explicit       bool     // module, resource: write a hand-written module.go instead of inferring it
	TS             bool     // app (web), page, resource: .ts templates instead of .gox (ADR 0008)
}

// Op is one file operation. Paths are slash-separated, relative to Root.
type Op struct {
	Path    string
	Content []byte
	// Update marks a modification of an existing file (as opposed to a new file).
	Update bool
	// Generated marks generator-owned output that may be regenerated in place
	// when the existing file carries GeneratedMarker.
	Generated bool
	// Remove deletes generator-owned output that is no longer needed. A file
	// without GeneratedMarker is a conflict; a missing file is a no-op.
	Remove bool
}

// GeneratedMarker identifies files that `garmi g wire` owns.
const GeneratedMarker = "garmi g wire"

// Plan is the output of a generator.
type Plan struct {
	Ops   []Op
	Notes []string
	// After runs once Ops are written, against the reloaded workspace (for
	// example `garmi g wire` for an app the plan added a feature to).
	After []AfterStep
}

// AfterStep is a generator that runs after a plan's files are written.
type AfterStep struct {
	Describe string // e.g. "garmi g wire -p web"
	Run      func(*Context) (*Plan, error)
}

func (p *Plan) add(path string, content []byte) {
	p.Ops = append(p.Ops, Op{Path: path, Content: content})
}

func (p *Plan) generated(path string, content []byte) {
	p.Ops = append(p.Ops, Op{Path: path, Content: content, Generated: true})
}

// remove records the deletion of a generated file.
func (p *Plan) remove(path string) {
	p.Ops = append(p.Ops, Op{Path: path, Remove: true})
}

// update records the new content of a file the plan modifies. A later
// update of the same path replaces the earlier one, so each file is written
// and reported once.
func (p *Plan) update(path string, content []byte) {
	for i, op := range p.Ops {
		if op.Path == path && op.Update {
			p.Ops[i].Content = content
			return
		}
	}
	p.Ops = append(p.Ops, Op{Path: path, Content: content, Update: true})
}

func (p *Plan) render(path, tmpl string, data any) error {
	b, err := templates.Render(tmpl, data)
	if err != nil {
		return err
	}
	if strings.HasSuffix(path, ".go") {
		if b, err = format.Source(b); err != nil {
			return fmt.Errorf("formatting %s: %w", path, err)
		}
	}
	p.add(path, b)
	return nil
}

// Generator is a named generator.
type Generator struct {
	Name  string
	Short string
	Run   func(*Context, Options) (*Plan, error)
}

var registry = map[string]Generator{}

func register(g Generator) { registry[g.Name] = g }

// Lookup returns the named generator.
func Lookup(name string) (Generator, bool) {
	g, ok := registry[name]
	return g, ok
}

// All returns every generator sorted by name.
func All() []Generator {
	out := make([]Generator, 0, len(registry))
	for _, g := range registry {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ConflictError lists files that exist with different content.
type ConflictError struct{ Paths []string }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("refusing to overwrite %d existing file(s) with different content (use --force to overwrite):\n  %s",
		len(e.Paths), strings.Join(e.Paths, "\n  "))
}

// Result reports what Apply did (or would do, for a dry run).
type Result struct {
	Created, Updated, Unchanged, Overwritten, Removed []string
}

// Apply writes plan under root. With dryRun nothing is written. Creating a
// file that already exists with different content is a conflict unless
// force is set; all conflicts are reported before anything is written.
// ApplyAll applies plan, then runs and applies its After steps against the
// reloaded workspace. With dryRun nothing is written and the After steps are
// reported as notes instead, since they read the files the plan would
// create. It returns the merged result and every note.
func ApplyAll(root string, plan *Plan, dryRun, force bool, now func() time.Time) (*Result, []string, error) {
	res, err := Apply(root, plan, dryRun, force)
	if err != nil {
		return nil, nil, err
	}
	notes := append([]string{}, plan.Notes...)
	for _, step := range plan.After {
		if dryRun {
			notes = append(notes, "would run "+step.Describe)
			continue
		}
		ws, err := workspace.Load(root)
		if err != nil {
			return res, notes, fmt.Errorf("%s: %w", step.Describe, err)
		}
		next, err := step.Run(&Context{Root: ws.Root, Workspace: ws, Now: now})
		if err != nil {
			return res, notes, fmt.Errorf("%s: %w", step.Describe, err)
		}
		r, ns, err := ApplyAll(root, next, false, force, now)
		if err != nil {
			return res, notes, fmt.Errorf("%s: %w", step.Describe, err)
		}
		res.Created = append(res.Created, r.Created...)
		res.Updated = append(res.Updated, r.Updated...)
		res.Overwritten = append(res.Overwritten, r.Overwritten...)
		res.Unchanged = append(res.Unchanged, r.Unchanged...)
		res.Removed = append(res.Removed, r.Removed...)
		notes = append(notes, ns...)
	}
	return res, notes, nil
}

func Apply(root string, plan *Plan, dryRun, force bool) (*Result, error) {
	res := &Result{}
	var conflicts []string
	type write struct {
		path   string
		data   []byte
		remove bool
	}
	var writes []write
	for _, op := range plan.Ops {
		abs := filepath.Join(root, filepath.FromSlash(op.Path))
		existing, err := os.ReadFile(abs)
		exists := err == nil
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if op.Remove {
			switch {
			case !exists:
			case isGenerated(existing):
				res.Removed = append(res.Removed, op.Path)
				writes = append(writes, write{path: abs, remove: true})
			default:
				conflicts = append(conflicts, op.Path)
			}
			continue
		}
		switch {
		case exists && bytes.Equal(existing, op.Content):
			res.Unchanged = append(res.Unchanged, op.Path)
			continue
		case op.Update && exists:
			res.Updated = append(res.Updated, op.Path)
		case op.Update:
			res.Created = append(res.Created, op.Path)
		case exists && op.Generated && isGenerated(existing):
			res.Updated = append(res.Updated, op.Path)
		case exists && !force:
			conflicts = append(conflicts, op.Path)
			continue
		case exists:
			res.Overwritten = append(res.Overwritten, op.Path)
		default:
			res.Created = append(res.Created, op.Path)
		}
		writes = append(writes, write{path: abs, data: op.Content})
	}
	if len(conflicts) > 0 {
		return nil, &ConflictError{Paths: conflicts}
	}
	if dryRun {
		return res, nil
	}
	for _, w := range writes {
		if w.remove {
			if err := os.Remove(w.path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(w.path), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(w.path, w.data, 0o644); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func isGenerated(b []byte) bool {
	return bytes.Contains(b, []byte(GeneratedMarker)) || bytes.HasPrefix(b, []byte("// Code generated by garmi"))
}

// --- naming ---------------------------------------------------------------

// words splits "user-profile", "user_profile", "UserProfile" into words.
func words(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = nil
		}
	}
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && i > 0 && (unicode.IsLower(rs[i-1]) || (i+1 < len(rs) && unicode.IsLower(rs[i+1]))):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return out
}

// Pascal returns "UserProfile".
func Pascal(s string) string {
	var b strings.Builder
	for _, w := range words(s) {
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return b.String()
}

// Camel returns "userProfile".
func Camel(s string) string {
	p := Pascal(s)
	if p == "" {
		return p
	}
	return strings.ToLower(p[:1]) + p[1:]
}

// Snake returns "user_profile".
func Snake(s string) string { return strings.Join(words(s), "_") }

// Kebab returns "user-profile".
func Kebab(s string) string { return strings.Join(words(s), "-") }

// PkgName returns a Go package name: "userprofile".
func PkgName(s string) string { return strings.Join(words(s), "") }

// Singular is a small English singularizer for entity names.
func Singular(s string) string {
	switch {
	case strings.HasSuffix(s, "ies") && len(s) > 3:
		return s[:len(s)-3] + "y"
	case strings.HasSuffix(s, "sses"), strings.HasSuffix(s, "xes"), strings.HasSuffix(s, "ches"):
		return s[:len(s)-2]
	case strings.HasSuffix(s, "ss"):
		return s
	case strings.HasSuffix(s, "s") && len(s) > 1:
		return s[:len(s)-1]
	}
	return s
}

// Plural is a small English pluralizer for route and table names.
func Plural(s string) string {
	switch {
	case strings.HasSuffix(s, "y") && len(s) > 1 && !strings.ContainsRune("aeiou", rune(s[len(s)-2])):
		return s[:len(s)-1] + "ies"
	case strings.HasSuffix(s, "s"), strings.HasSuffix(s, "x"), strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	}
	return s + "s"
}

func validName(s string) error {
	if s == "" {
		return errors.New("a name is required")
	}
	if len(words(s)) == 0 || !unicode.IsLetter(rune(s[0])) {
		return fmt.Errorf("invalid name %q: use letters, digits, '-' or '_', starting with a letter", s)
	}
	for _, r := range s {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_') {
			return fmt.Errorf("invalid name %q: use letters, digits, '-' or '_'", s)
		}
	}
	return nil
}

func readFile(root, rel string) ([]byte, error) {
	return os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
}

// readDir lists the entry names of a directory relative to root.
func readDir(root, rel string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out, nil
}

func exists(root, rel string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil
}
