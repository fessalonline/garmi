package scheduler

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fessalonline/garmi/internal/workspace"
)

// Node is a (project, task) pair in the execution DAG.
type Node struct {
	Task *Task
	Deps []*Node
}

// ID returns "project:task".
func (n *Node) ID() string { return n.Task.ID() }

// Plan is a DAG of nodes in deterministic topological order.
type Plan struct {
	Nodes []*Node
}

// IDs returns node IDs in plan order.
func (p *Plan) IDs() []string {
	out := make([]string, len(p.Nodes))
	for i, n := range p.Nodes {
		out[i] = n.ID()
	}
	return out
}

// TaskCycleError reports a cycle among task dependencies.
type TaskCycleError struct{ Path []string }

func (e *TaskCycleError) Error() string {
	return "task dependency cycle: " + strings.Join(e.Path, " -> ")
}

// BuildPlan creates the DAG for running tasks in projects (all projects that
// declare a task when projects is empty), expanding dependsOn.
func BuildPlan(ws *workspace.Workspace, g *workspace.Graph, tasks, projects []string) (*Plan, error) {
	if len(tasks) == 0 {
		return nil, errors.New("no task given")
	}
	nodes := map[string]*Node{}
	deps := map[string][]string{}

	var add func(p *workspace.Project, task string) (string, error)
	add = func(p *workspace.Project, task string) (string, error) {
		id := p.Name + ":" + task
		if _, ok := nodes[id]; ok {
			return id, nil
		}
		cfg, ok := ws.Config.ResolveTask(p.Config, task)
		if !ok {
			return "", fmt.Errorf("project %s has no task %q (declared: %s)", p.Name, task, strings.Join(declared(p), ", "))
		}
		var depProjects []*workspace.Project
		for _, d := range g.TransitiveDeps(p.Name) {
			dp, _ := ws.Project(d)
			depProjects = append(depProjects, dp)
		}
		nodes[id] = &Node{Task: &Task{Project: p, Name: task, Config: cfg, WorkspaceRoot: ws.Root,
			GlobalInputs: ws.Config.GlobalInputs, DepProjects: depProjects}}
		for _, d := range cfg.DependsOn {
			if up, ok := strings.CutPrefix(d, "^"); ok {
				for _, depName := range g.Deps(p.Name) {
					dp, _ := ws.Project(depName)
					if _, has := dp.Config.Tasks[up]; !has {
						continue
					}
					did, err := add(dp, up)
					if err != nil {
						return "", err
					}
					deps[id] = append(deps[id], did)
				}
				continue
			}
			did, err := add(p, d)
			if err != nil {
				return "", fmt.Errorf("%s dependsOn %q: %w", id, d, err)
			}
			deps[id] = append(deps[id], did)
		}
		return id, nil
	}

	for _, task := range tasks {
		if len(projects) == 0 {
			found := false
			for _, p := range ws.Projects {
				if _, ok := p.Config.Tasks[task]; ok {
					found = true
					if _, err := add(p, task); err != nil {
						return nil, err
					}
				}
			}
			if !found {
				return nil, fmt.Errorf("no project declares task %q", task)
			}
			continue
		}
		for _, name := range projects {
			p, err := ws.MustProject(name)
			if err != nil {
				return nil, err
			}
			if _, err := add(p, task); err != nil {
				return nil, err
			}
		}
	}

	ids := make([]string, 0, len(nodes))
	for id := range nodes {
		ids = append(ids, id)
		slices.Sort(deps[id])
		deps[id] = slices.Compact(deps[id])
	}
	sort.Strings(ids)
	order, err := topo(ids, deps)
	if err != nil {
		return nil, err
	}
	plan := &Plan{}
	for _, id := range order {
		n := nodes[id]
		for _, d := range deps[id] {
			n.Deps = append(n.Deps, nodes[d])
		}
		plan.Nodes = append(plan.Nodes, n)
	}
	return plan, nil
}

func declared(p *workspace.Project) []string {
	var out []string
	for t := range p.Config.Tasks {
		out = append(out, t)
	}
	sort.Strings(out)
	if len(out) == 0 {
		return []string{"none"}
	}
	return out
}

// topo orders ids (sorted) so dependencies come first, failing on cycles.
func topo(ids []string, deps map[string][]string) ([]string, error) {
	state := map[string]int{}
	var order, path []string
	var visit func(id string) error
	visit = func(id string) error {
		switch state[id] {
		case 2:
			return nil
		case 1:
			i := slices.Index(path, id)
			return &TaskCycleError{Path: append(slices.Clone(path[i:]), id)}
		}
		state[id] = 1
		path = append(path, id)
		for _, d := range deps[id] {
			if err := visit(d); err != nil {
				return err
			}
		}
		path = path[:len(path)-1]
		state[id] = 2
		order = append(order, id)
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// Clock abstracts time for deterministic tests.
type Clock interface{ Now() time.Time }

// SystemClock is the real clock.
type SystemClock struct{}

// Now implements Clock.
func (SystemClock) Now() time.Time { return time.Now() }

// Status is the outcome of a node.
type Status string

// Node outcomes.
const (
	StatusSuccess  Status = "success"
	StatusCacheHit Status = "cached"
	StatusFailed   Status = "failed"
	StatusSkipped  Status = "skipped"
)

// Result is the outcome of one node.
type Result struct {
	ID       string
	Project  string
	Task     string
	Status   Status
	Key      string
	Command  string
	Duration time.Duration
	Err      error
	Logs     []byte
	// streamed is set for long-running tasks whose output was already
	// written line by line.
	streamed bool
}

// Summary is the outcome of a run, with results in plan order.
type Summary struct {
	Results []Result
}

// Failed reports whether any node failed or was skipped.
func (s *Summary) Failed() bool {
	for _, r := range s.Results {
		if r.Status == StatusFailed || r.Status == StatusSkipped {
			return true
		}
	}
	return false
}

// Count returns the number of results with status st.
func (s *Summary) Count(st Status) int {
	n := 0
	for _, r := range s.Results {
		if r.Status == st {
			n++
		}
	}
	return n
}

// Scheduler executes plans.
type Scheduler struct {
	Executors *Registry
	Cache     Cache
	Clock     Clock
	// Parallel bounds concurrent nodes; <= 0 means runtime.NumCPU().
	Parallel int
	// SkipCache disables cache reads (results are still written).
	SkipCache bool
	// Getenv reads environment variables for cache keys; defaults to os.LookupEnv.
	Getenv func(string) (string, bool)
	// Out receives task output, prefixed with "project:task | ". Each task's
	// output is flushed as one block when the task finishes.
	Out io.Writer

	outMu sync.Mutex
}

func (s *Scheduler) defaults() {
	if s.Clock == nil {
		s.Clock = SystemClock{}
	}
	if s.Getenv == nil {
		s.Getenv = os.LookupEnv
	}
	if s.Parallel <= 0 {
		s.Parallel = runtime.NumCPU()
	}
	if s.Out == nil {
		s.Out = io.Discard
	}
	if s.Cache == nil {
		s.Cache = NewMemoryCache()
	}
}

// Run executes plan. Independent nodes run concurrently (up to Parallel); a
// node runs only after all of its dependencies succeeded, otherwise it is
// skipped. Run returns an error only for infrastructure problems; task
// failures are reported in the Summary.
func (s *Scheduler) Run(ctx context.Context, plan *Plan) (*Summary, error) {
	s.defaults()
	hasher := NewHasher()
	results := make([]Result, len(plan.Nodes))
	index := map[*Node]int{}
	done := make([]chan struct{}, len(plan.Nodes))
	for i, n := range plan.Nodes {
		index[n] = i
		done[i] = make(chan struct{})
	}
	sem := make(chan struct{}, s.Parallel)
	var wg sync.WaitGroup
	for i, n := range plan.Nodes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(done[i])
			var upstream []string
			for _, d := range n.Deps {
				<-done[index[d]]
				dr := results[index[d]]
				if dr.Status != StatusSuccess && dr.Status != StatusCacheHit {
					results[i] = Result{ID: n.ID(), Project: n.Task.Project.Name, Task: n.Task.Name, Status: StatusSkipped,
						Err: fmt.Errorf("dependency %s %s", d.ID(), dr.Status)}
					return
				}
				upstream = append(upstream, dr.Key)
			}
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[i] = Result{ID: n.ID(), Project: n.Task.Project.Name, Task: n.Task.Name, Status: StatusSkipped, Err: ctx.Err()}
				return
			}
			defer func() { <-sem }()
			results[i] = s.runNode(ctx, n, upstream, hasher)
			s.flush(results[i])
		}()
	}
	wg.Wait()
	return &Summary{Results: results}, nil
}

func (s *Scheduler) runNode(ctx context.Context, n *Node, upstream []string, h *Hasher) (res Result) {
	t := n.Task
	res = Result{ID: n.ID(), Project: t.Project.Name, Task: t.Name}
	start := s.Clock.Now()
	defer func() { res.Duration = s.Clock.Now().Sub(start) }()

	exec, err := s.Executors.Get(t.Config.Executor)
	if err != nil {
		res.Status, res.Err = StatusFailed, err
		return res
	}
	inv, err := exec.Prepare(ctx, t)
	if err != nil {
		res.Status, res.Err = StatusFailed, err
		return res
	}
	res.Command = inv.String()
	if isLongRunning(exec) {
		s.outMu.Lock()
		fmt.Fprintf(s.Out, "%s | > %s\n", res.ID, res.Command)
		s.outMu.Unlock()
		pw := &PrefixWriter{Out: s.Out, Mu: &s.outMu, Prefix: res.ID, Color: Color(t.Project.Name), Colored: UseColor(s.Out)}
		err := exec.Execute(ctx, t, inv, pw)
		pw.Flush()
		res.streamed = true
		res.Status = StatusSuccess
		if err != nil {
			res.Status, res.Err = StatusFailed, err
		}
		return res
	}
	key, err := s.Key(n, inv, upstream, h)
	if err != nil {
		res.Status, res.Err = StatusFailed, fmt.Errorf("computing cache key: %w", err)
		return res
	}
	res.Key = key
	cacheable := t.Config.Cacheable()

	if cacheable && !s.SkipCache {
		if e, err := s.Cache.Get(ctx, key); err == nil {
			if err := RestoreOutputs(t.Project.Dir, e.Outputs); err != nil {
				res.Status, res.Err = StatusFailed, fmt.Errorf("restoring cached outputs: %w", err)
				return res
			}
			res.Status, res.Logs = StatusCacheHit, e.Logs
			return res
		} else if !errors.Is(err, ErrCacheMiss) {
			res.Logs = fmt.Appendf(nil, "warning: cache read failed: %v\n", err)
		}
	}

	var buf bytes.Buffer
	err = exec.Execute(ctx, t, inv, &buf)
	res.Logs = append(res.Logs, buf.Bytes()...)
	if err != nil {
		res.Status, res.Err = StatusFailed, err
		return res
	}
	res.Status = StatusSuccess
	if cacheable {
		outputs, err := CollectOutputs(t.Project.Dir, t.Config.Outputs)
		if err != nil {
			res.Status, res.Err = StatusFailed, fmt.Errorf("collecting outputs: %w", err)
			return res
		}
		entry := &Entry{Key: key, Project: t.Project.Name, Task: t.Name, Logs: buf.Bytes(), Outputs: outputs,
			CreatedAt: s.Clock.Now(), Duration: s.Clock.Now().Sub(start)}
		if err := s.Cache.Put(ctx, entry); err != nil {
			res.Logs = fmt.Appendf(res.Logs, "warning: cache write failed: %v\n", err)
		}
	}
	return res
}

// Key computes the cache key for a node.
func (s *Scheduler) Key(n *Node, inv Invocation, upstream []string, h *Hasher) (string, error) {
	t := n.Task
	inputs := t.Config.Inputs
	if len(inputs) == 0 {
		inputs = []string{"**"}
	}
	inputs = append(slices.Clone(inputs), negate(t.Config.Outputs)...)
	in, err := h.HashGlobs(t.Project.Dir, t.Project.Rel, inputs)
	if err != nil {
		return "", err
	}
	gl, err := h.HashGlobs(t.WorkspaceRoot, "", t.GlobalInputs)
	if err != nil {
		return "", err
	}
	env := map[string]string{}
	for _, name := range t.Config.Env {
		if v, ok := s.Getenv(name); ok {
			env[name] = v
		} else {
			env[name] = "\x00unset"
		}
	}
	var depSources []FileHash
	for _, dp := range t.DepProjects {
		hs, err := h.HashGlobs(dp.Dir, dp.Rel, []string{"**", "!dist/**"})
		if err != nil {
			return "", err
		}
		depSources = append(depSources, hs...)
	}
	return ComputeKey(KeyInput{
		Project: t.Project.Name, Task: t.Name, Executor: t.Config.Executor, Invocation: inv,
		Env: env, Inputs: in, GlobalInputs: gl, Upstream: upstream, DepSources: depSources,
	}), nil
}

func negate(globs []string) []string {
	out := make([]string, len(globs))
	for i, g := range globs {
		out[i] = "!" + g
	}
	return out
}

func (s *Scheduler) flush(r Result) {
	if r.streamed {
		if r.Err != nil {
			s.outMu.Lock()
			fmt.Fprintf(s.Out, "%s | error: %v\n", r.ID, r.Err)
			s.outMu.Unlock()
		}
		return
	}
	s.outMu.Lock()
	defer s.outMu.Unlock()
	prefix := r.ID + " | "
	label := map[Status]string{StatusSuccess: "done", StatusCacheHit: "cache hit", StatusFailed: "FAILED"}[r.Status]
	fmt.Fprintf(s.Out, "%s> %s (%s)\n", prefix, r.Command, label)
	sc := bufio.NewScanner(bytes.NewReader(r.Logs))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		fmt.Fprintf(s.Out, "%s%s\n", prefix, sc.Text())
	}
	if r.Err != nil {
		fmt.Fprintf(s.Out, "%serror: %v\n", prefix, r.Err)
	}
}

// VerifyReport is the result of Verify.
type VerifyReport struct {
	// Checked lists node IDs whose cached entry was re-run and compared.
	Checked []string
	// Uncached lists sampled node IDs with no cache entry to compare.
	Uncached []string
	Defects  []Defect
}

// Defect is a cached result that differs from a fresh run.
type Defect struct {
	ID     string
	Key    string
	Reason string
}

// Verify detects non-hermetic tasks: it runs plan normally (filling the
// cache), then re-executes up to sample cacheable nodes (all when sample <=
// 0) with the cache bypassed and compares their outputs with the cached
// entry. Sampling uses rng, so a fixed seed gives a reproducible sample.
func (s *Scheduler) Verify(ctx context.Context, plan *Plan, sample int, rng *rand.Rand) (*VerifyReport, error) {
	s.defaults()
	sum, err := s.Run(ctx, plan)
	if err != nil {
		return nil, err
	}
	if sum.Failed() {
		return nil, fmt.Errorf("cannot verify: the run failed (%d failed, %d skipped)", sum.Count(StatusFailed), sum.Count(StatusSkipped))
	}
	var candidates []int
	for i, n := range plan.Nodes {
		if n.Task.Config.Cacheable() {
			candidates = append(candidates, i)
		}
	}
	if rng != nil {
		rng.Shuffle(len(candidates), func(i, j int) { candidates[i], candidates[j] = candidates[j], candidates[i] })
	}
	if sample > 0 && sample < len(candidates) {
		candidates = candidates[:sample]
	}
	sort.Ints(candidates) // re-run in plan order so dependencies' outputs exist
	rep := &VerifyReport{}
	for _, i := range candidates {
		n, r := plan.Nodes[i], sum.Results[i]
		cached, err := s.Cache.Get(ctx, r.Key)
		if errors.Is(err, ErrCacheMiss) {
			rep.Uncached = append(rep.Uncached, n.ID())
			continue
		}
		if err != nil {
			return nil, err
		}
		exec, err := s.Executors.Get(n.Task.Config.Executor)
		if err != nil {
			return nil, err
		}
		inv, err := exec.Prepare(ctx, n.Task)
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if err := exec.Execute(ctx, n.Task, inv, &buf); err != nil {
			rep.Defects = append(rep.Defects, Defect{ID: n.ID(), Key: r.Key, Reason: "fresh run failed but a cached success exists: " + err.Error()})
			continue
		}
		fresh, err := CollectOutputs(n.Task.Project.Dir, n.Task.Config.Outputs)
		if err != nil {
			return nil, err
		}
		rep.Checked = append(rep.Checked, n.ID())
		if diff := diffOutputs(cached.Outputs, fresh); diff != "" {
			rep.Defects = append(rep.Defects, Defect{ID: n.ID(), Key: r.Key, Reason: diff})
		}
	}
	return rep, nil
}

func diffOutputs(cached, fresh []OutputFile) string {
	cm := map[string]string{}
	for _, o := range cached {
		cm[o.Path] = o.Hash
	}
	fm := map[string]string{}
	for _, o := range fresh {
		fm[o.Path] = o.Hash
	}
	var diffs []string
	for p, h := range cm {
		switch fh, ok := fm[p]; {
		case !ok:
			diffs = append(diffs, p+": in cache, not produced by fresh run")
		case fh != h:
			diffs = append(diffs, p+": content differs (non-deterministic output or undeclared input)")
		}
	}
	for p := range fm {
		if _, ok := cm[p]; !ok {
			diffs = append(diffs, p+": produced by fresh run, missing from cache")
		}
	}
	sort.Strings(diffs)
	return strings.Join(diffs, "; ")
}
