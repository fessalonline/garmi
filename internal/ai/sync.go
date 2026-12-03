package ai

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fessalonline/garmi/internal/ai/adapters"
	"github.com/fessalonline/garmi/internal/ai/packs"
)

// LockFile records the hash of every managed fragment, so sync can tell hand
// edits from outdated content and remove fragments that are no longer
// generated.
const LockFile = "garmi-ai.lock"

// MCPToolNames are the tools `garmi ai mcp` serves.
var MCPToolNames = []string{"workspace_graph", "affected_projects", "task_runner", "cache_status", "generator_invoke", "typecheck_gox", "resolve_types"}

// Lock is garmi-ai.lock.
type Lock struct {
	Version   int                  `json:"version"`
	Fragments map[string]LockEntry `json:"fragments"`
}

// LockEntry is one managed fragment.
type LockEntry struct {
	Path   string   `json:"path"`
	Kind   string   `json:"kind"`
	Target string   `json:"target"`
	SHA256 string   `json:"sha256"`
	Key    []string `json:"key,omitempty"`
}

func readLock(root string) (*Lock, error) {
	l := &Lock{Version: 1, Fragments: map[string]LockEntry{}}
	b, err := os.ReadFile(filepath.Join(root, LockFile))
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, l); err != nil {
		return nil, fmt.Errorf("%s: %w", LockFile, err)
	}
	if l.Fragments == nil {
		l.Fragments = map[string]LockEntry{}
	}
	return l, nil
}

func (l *Lock) save(root string) error {
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, LockFile), append(b, '\n'), 0o644)
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Input builds the adapter input for a manifest.
func Input(m *Manifest) (*adapters.Input, error) {
	in := &adapters.Input{Targets: m.Targets, AgentsMd: m.Rules.AgentsMd != "off", Sources: m.Rules.Sources, MCPToolsNames: MCPToolNames}
	seen := map[string]string{}
	for _, p := range m.Packs {
		skills, err := packs.Skills(p)
		if err != nil {
			return nil, err
		}
		for _, s := range skills {
			if prev, dup := seen[s.Name]; dup {
				return nil, fmt.Errorf("skill %q is in packs %s and %s", s.Name, prev, p)
			}
			seen[s.Name] = p
			in.Skills = append(in.Skills, s)
		}
	}
	for _, name := range m.Agents {
		a, err := packs.LoadAgent(name)
		if err != nil {
			return nil, err
		}
		in.Agents = append(in.Agents, a)
	}
	in.MCP = adapters.MCPServer{Disabled: m.MCP.Disabled, Transport: m.MCP.Transport, Command: "garmi", Args: []string{"ai", "mcp"}}
	if m.MCP.Transport == "http" {
		in.MCP.URL = "http://" + m.MCP.HTTP.Addr + "/mcp"
	}
	return in, nil
}

// Render returns the managed fragments of a manifest. Fragments that several
// targets share (AGENTS.md, .agents/skills) appear once.
func Render(m *Manifest) ([]adapters.Fragment, error) {
	in, err := Input(m)
	if err != nil {
		return nil, err
	}
	byID := map[string]adapters.Fragment{}
	var order []string
	for _, t := range m.Targets {
		ad, err := adapters.Get(t)
		if err != nil {
			return nil, err
		}
		for _, f := range ad.Render(in) {
			if prev, ok := byID[f.ID()]; ok {
				if prev.Content != f.Content {
					return nil, fmt.Errorf("targets %s and %s render different content for %s", prev.Target, f.Target, f.ID())
				}
				continue
			}
			byID[f.ID()] = f
			order = append(order, f.ID())
		}
	}
	sort.Strings(order)
	out := make([]adapters.Fragment, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out, nil
}

// State classifies a fragment.
type State string

// Fragment states.
const (
	StateOK       State = "ok"
	StateMissing  State = "missing"  // not on disk
	StateOutdated State = "outdated" // unchanged since the last sync, but the manifest or Garmi changed
	StateModified State = "modified" // edited by hand since the last sync
	StateConflict State = "conflict" // an existing file Garmi did not write
	StateStale    State = "stale"    // written by a previous sync, no longer generated
)

// Change is the plan for one fragment.
type Change struct {
	ID     string
	Path   string
	Target string
	Kind   string
	State  State
}

// Report is the result of Check or Sync.
type Report struct {
	Changes []Change
	// Kept lists stale files left in place because they were edited by hand.
	Kept []string
}

// Drift reports whether anything differs from the manifest.
func (r *Report) Drift() []Change {
	var out []Change
	for _, c := range r.Changes {
		if c.State != StateOK {
			out = append(out, c)
		}
	}
	return out
}

// Count returns the number of changes in a state.
func (r *Report) Count(s State) int {
	n := 0
	for _, c := range r.Changes {
		if c.State == s {
			n++
		}
	}
	return n
}

type planned struct {
	frag    adapters.Fragment
	current *string
	change  Change
}

func plan(root string, m *Manifest, lock *Lock) ([]planned, []Change, error) {
	frags, err := Render(m)
	if err != nil {
		return nil, nil, err
	}
	var out []planned
	desired := map[string]bool{}
	for _, f := range frags {
		desired[f.ID()] = true
		cur, err := current(root, f)
		if err != nil {
			return nil, nil, err
		}
		c := Change{ID: f.ID(), Path: f.Path, Target: f.Target, Kind: f.Kind.String(), State: StateOK}
		entry, locked := lock.Fragments[f.ID()]
		switch {
		case cur == nil:
			c.State = StateMissing
		case *cur == f.Content:
		case locked && entry.SHA256 == hash(*cur):
			c.State = StateOutdated
		case locked:
			c.State = StateModified
		case f.Kind == adapters.File:
			c.State = StateConflict
		default:
			c.State = StateOutdated // a block or key Garmi owns, written elsewhere
		}
		out = append(out, planned{frag: f, current: cur, change: c})
	}
	var stale []Change
	for _, id := range sortedKeys(lock.Fragments) {
		if desired[id] {
			continue
		}
		e := lock.Fragments[id]
		stale = append(stale, Change{ID: id, Path: e.Path, Target: e.Target, Kind: e.Kind, State: StateStale})
	}
	return out, stale, nil
}

// Check compares the workspace with the manifest without writing.
func Check(root string, m *Manifest) (*Report, error) {
	lock, err := readLock(root)
	if err != nil {
		return nil, err
	}
	ps, stale, err := plan(root, m, lock)
	if err != nil {
		return nil, err
	}
	r := &Report{}
	for _, p := range ps {
		r.Changes = append(r.Changes, p.change)
	}
	for _, s := range stale {
		if e := lock.Fragments[s.ID]; exists(root, e) {
			r.Changes = append(r.Changes, s)
		}
	}
	return r, nil
}

// ConflictError lists existing files Garmi would overwrite.
type ConflictError struct{ Paths []string }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("refusing to overwrite %d file(s) not written by garmi ai sync (use --force):\n  %s", len(e.Paths), strings.Join(e.Paths, "\n  "))
}

// Sync writes every fragment, removes stale ones and updates the lock.
// Existing files Garmi did not write are conflicts unless force is set.
func Sync(root string, m *Manifest, force bool) (*Report, error) {
	lock, err := readLock(root)
	if err != nil {
		return nil, err
	}
	ps, stale, err := plan(root, m, lock)
	if err != nil {
		return nil, err
	}
	var conflicts []string
	for _, p := range ps {
		if p.change.State == StateConflict && !force {
			conflicts = append(conflicts, p.frag.Path)
		}
	}
	if len(conflicts) > 0 {
		return nil, &ConflictError{Paths: conflicts}
	}
	r := &Report{}
	next := &Lock{Version: 1, Fragments: map[string]LockEntry{}}
	for _, p := range ps {
		if p.change.State != StateOK {
			if err := write(root, p.frag); err != nil {
				return nil, fmt.Errorf("%s: %w", p.frag.Path, err)
			}
		}
		r.Changes = append(r.Changes, p.change)
		next.Fragments[p.frag.ID()] = LockEntry{Path: p.frag.Path, Kind: p.frag.Kind.String(), Target: p.frag.Target, SHA256: hash(p.frag.Content), Key: p.frag.Key}
	}
	for _, s := range stale {
		e := lock.Fragments[s.ID]
		if !exists(root, e) {
			continue
		}
		kept, err := remove(root, e)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Path, err)
		}
		if kept {
			r.Kept = append(r.Kept, e.Path)
		}
		r.Changes = append(r.Changes, s)
	}
	if err := next.save(root); err != nil {
		return nil, err
	}
	return r, nil
}

// --- fragment I/O -------------------------------------------------------------

func abs(root, rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }

func readOptional(p string) (string, bool, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	return string(b), err == nil, err
}

// current returns the fragment's content on disk, or nil if absent.
func current(root string, f adapters.Fragment) (*string, error) {
	text, ok, err := readOptional(abs(root, f.Path))
	if err != nil || !ok {
		return nil, err
	}
	switch f.Kind {
	case adapters.File:
		return &text, nil
	case adapters.MarkdownBlock:
		return block(text, adapters.BlockBegin, adapters.BlockEnd), nil
	case adapters.TOMLBlock:
		return block(text, adapters.TOMLBegin, adapters.TOMLEnd), nil
	case adapters.Line:
		for _, l := range strings.Split(text, "\n") {
			if strings.TrimSpace(l) == f.Content {
				return &f.Content, nil
			}
		}
		return nil, nil
	case adapters.JSONKey:
		obj, err := parseJSONObject(text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Path, err)
		}
		v, ok := getKey(obj, f.Key)
		if !ok {
			return nil, nil
		}
		s := jsonIndent(v)
		return &s, nil
	}
	return nil, fmt.Errorf("unknown fragment kind %v", f.Kind)
}

func block(text, begin, end string) *string {
	i := strings.Index(text, begin)
	if i < 0 {
		return nil
	}
	rest := text[i+len(begin):]
	j := strings.Index(rest, end)
	if j < 0 {
		return nil
	}
	s := strings.TrimPrefix(rest[:j], "\n")
	return &s
}

func setBlock(text, begin, end, content string) string {
	b := begin + "\n" + content
	if !strings.HasSuffix(content, "\n") {
		b += "\n"
	}
	b += end
	if i := strings.Index(text, begin); i >= 0 {
		if j := strings.Index(text[i:], end); j >= 0 {
			return text[:i] + b + text[i+j+len(end):]
		}
	}
	if strings.TrimSpace(text) == "" {
		return b + "\n"
	}
	return strings.TrimRight(text, "\n") + "\n\n" + b + "\n"
}

func removeBlock(text, begin, end string) string {
	i := strings.Index(text, begin)
	if i < 0 {
		return text
	}
	j := strings.Index(text[i:], end)
	if j < 0 {
		return text
	}
	out := strings.TrimRight(text[:i], "\n") + "\n" + strings.TrimLeft(text[i+j+len(end):], "\n")
	if strings.TrimSpace(out) == "" {
		return ""
	}
	return strings.TrimLeft(out, "\n")
}

func write(root string, f adapters.Fragment) error {
	p := abs(root, f.Path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	text, _, err := readOptional(p)
	if err != nil {
		return err
	}
	var out string
	switch f.Kind {
	case adapters.File:
		out = f.Content
	case adapters.MarkdownBlock:
		out = setBlock(text, adapters.BlockBegin, adapters.BlockEnd, f.Content)
	case adapters.TOMLBlock:
		out = setBlock(text, adapters.TOMLBegin, adapters.TOMLEnd, f.Content)
	case adapters.Line:
		b := adapters.BlockBegin + "\n" + f.Content + "\n" + adapters.BlockEnd + "\n"
		if strings.TrimSpace(text) != "" {
			b += "\n" + text
		}
		out = b
	case adapters.JSONKey:
		obj, err := parseJSONObject(text)
		if err != nil {
			return err
		}
		var v any
		if err := json.Unmarshal([]byte(f.Content), &v); err != nil {
			return err
		}
		setKey(obj, f.Key, v)
		out = jsonIndent(obj) + "\n"
	}
	return os.WriteFile(p, []byte(out), 0o644)
}

// exists reports whether a locked fragment is still on disk.
func exists(root string, e LockEntry) bool {
	k := kindOf(e.Kind)
	if k == adapters.Line { // a Line is written as a managed block
		k = adapters.MarkdownBlock
	}
	cur, err := current(root, adapters.Fragment{Path: e.Path, Kind: k, Key: e.Key})
	return err == nil && cur != nil
}

func kindOf(s string) adapters.Kind {
	for k := adapters.File; k <= adapters.Line; k++ {
		if k.String() == s {
			return k
		}
	}
	return adapters.File
}

// remove deletes a stale fragment. A whole file edited by hand is kept.
func remove(root string, e LockEntry) (kept bool, err error) {
	p := abs(root, e.Path)
	text, ok, err := readOptional(p)
	if err != nil || !ok {
		return false, err
	}
	var out string
	switch kindOf(e.Kind) {
	case adapters.File:
		if hash(text) != e.SHA256 {
			return true, nil
		}
		if err := os.Remove(p); err != nil {
			return false, err
		}
		removeEmptyDirs(root, filepath.Dir(p))
		return false, nil
	case adapters.MarkdownBlock, adapters.Line:
		out = removeBlock(text, adapters.BlockBegin, adapters.BlockEnd)
	case adapters.TOMLBlock:
		out = removeBlock(text, adapters.TOMLBegin, adapters.TOMLEnd)
	case adapters.JSONKey:
		obj, err := parseJSONObject(text)
		if err != nil {
			return false, err
		}
		deleteKey(obj, e.Key)
		if len(obj) == 0 {
			out = ""
		} else {
			out = jsonIndent(obj) + "\n"
		}
	}
	if out == "" {
		err := os.Remove(p)
		removeEmptyDirs(root, filepath.Dir(p))
		return false, err
	}
	return false, os.WriteFile(p, []byte(out), 0o644)
}

func removeEmptyDirs(root, dir string) {
	root = filepath.Clean(root)
	for dir != root && strings.HasPrefix(dir, root) {
		if err := os.Remove(dir); err != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}

func parseJSONObject(text string) (map[string]any, error) {
	obj := map[string]any{}
	if strings.TrimSpace(text) == "" {
		return obj, nil
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil {
		return nil, fmt.Errorf("not a JSON object: %w", err)
	}
	return obj, nil
}

func getKey(obj map[string]any, key []string) (any, bool) {
	var cur any = obj
	for _, k := range key {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[k]; !ok {
			return nil, false
		}
	}
	return cur, true
}

func setKey(obj map[string]any, key []string, v any) {
	m := obj
	for _, k := range key[:len(key)-1] {
		next, ok := m[k].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[k] = next
		}
		m = next
	}
	m[key[len(key)-1]] = v
}

func deleteKey(obj map[string]any, key []string) {
	m := obj
	parents := []map[string]any{obj}
	for _, k := range key[:len(key)-1] {
		next, ok := m[k].(map[string]any)
		if !ok {
			return
		}
		m = next
		parents = append(parents, m)
	}
	delete(m, key[len(key)-1])
	for i := len(parents) - 1; i > 0; i-- {
		if len(parents[i]) == 0 {
			delete(parents[i-1], key[i-1])
		}
	}
}

func jsonIndent(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimRight(b.String(), "\n")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
