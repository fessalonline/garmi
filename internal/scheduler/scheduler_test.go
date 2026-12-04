package scheduler_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"

	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/scheduler/schedulertest"
	"github.com/fessalonline/garmi/internal/workspace"
)

// fakeClock advances one second per Now call.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Second)
	return c.t
}

// copyExec "builds" by concatenating the project's src/*.txt into dist/out.txt.
// fail lists task IDs that fail; nondeterministic makes output vary per run.
type copyExec struct {
	mu               sync.Mutex
	order            []string
	running, maxConc int32
	fail             map[string]bool
	nondeterministic bool
	runs             atomic.Int32
}

func (e *copyExec) Name() string { return "copy" }

func (e *copyExec) Prepare(_ context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	return scheduler.Invocation{Command: "copy", Args: []string{"src", "dist/out.txt"}, Dir: t.Project.Rel}, nil
}

func (e *copyExec) Execute(_ context.Context, t *scheduler.Task, _ scheduler.Invocation, out io.Writer) error {
	n := atomic.AddInt32(&e.running, 1)
	for {
		m := atomic.LoadInt32(&e.maxConc)
		if n <= m || atomic.CompareAndSwapInt32(&e.maxConc, m, n) {
			break
		}
	}
	time.Sleep(10 * time.Millisecond)
	atomic.AddInt32(&e.running, -1)
	e.mu.Lock()
	e.order = append(e.order, t.ID())
	e.mu.Unlock()
	run := e.runs.Add(1)
	if e.fail[t.ID()] {
		return errors.New("boom")
	}
	files, _ := filepath.Glob(filepath.Join(t.Project.Dir, "src", "*.txt"))
	var b bytes.Buffer
	for _, f := range files {
		data, _ := os.ReadFile(f)
		b.Write(data)
	}
	if e.nondeterministic {
		fmt.Fprintf(&b, "run %d", run)
	}
	_ = os.MkdirAll(filepath.Join(t.Project.Dir, "dist"), 0o755)
	fmt.Fprintf(out, "built %s\n", t.Project.Name)
	return os.WriteFile(filepath.Join(t.Project.Dir, "dist", "out.txt"), b.Bytes(), 0o644)
}

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}
}

// fixture: app -> (lib, util), lib -> util, plus an independent "other".
func fixture(t *testing.T) (*workspace.Workspace, *workspace.Graph) {
	root := t.TempDir()
	proj := func(name string, deps ...string) string {
		return fmt.Sprintf("name: %s\ndependencies: [%s]\ntasks:\n  build: {}\n  test:\n    executor: copy\n    dependsOn: [build]\n    cache: false\n", name, strings.Join(deps, ", "))
	}
	write(t, root, map[string]string{
		"garmi.yaml": `version: 1
discovery: ["p/*"]
globalInputs: ["global.cfg"]
targetDefaults:
  build:
    executor: copy
    inputs: ["src/**"]
    outputs: ["dist/**"]
    dependsOn: ["^build"]
    env: [BUILD_MODE]
`,
		"global.cfg":           "v1",
		"p/app/project.yaml":   proj("app", "lib", "util"),
		"p/app/src/a.txt":      "app",
		"p/lib/project.yaml":   proj("lib", "util"),
		"p/lib/src/a.txt":      "lib",
		"p/util/project.yaml":  proj("util"),
		"p/util/src/a.txt":     "util",
		"p/other/project.yaml": proj("other"),
		"p/other/src/a.txt":    "other",
	})
	ws, err := workspace.Load(root)
	require.NoError(t, err)
	g, err := workspace.NewGraph(ws)
	require.NoError(t, err)
	return ws, g
}

func newScheduler(exec scheduler.Executor, cache scheduler.Cache, env map[string]string) *scheduler.Scheduler {
	return &scheduler.Scheduler{
		Executors: scheduler.NewRegistry(exec),
		Cache:     cache,
		Clock:     &fakeClock{},
		Parallel:  4,
		Getenv: func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		},
	}
}

func statuses(s *scheduler.Summary) map[string]scheduler.Status {
	out := map[string]scheduler.Status{}
	for _, r := range s.Results {
		out[r.ID] = r.Status
	}
	return out
}

func TestBuildPlanExpandsDependsOn(t *testing.T) {
	ws, g := fixture(t)
	plan, err := scheduler.BuildPlan(ws, g, []string{"build"}, []string{"app"})
	require.NoError(t, err)
	assert.Equal(t, []string{"util:build", "lib:build", "app:build"}, plan.IDs())

	plan, err = scheduler.BuildPlan(ws, g, []string{"test"}, []string{"lib"})
	require.NoError(t, err)
	assert.Equal(t, []string{"util:build", "lib:build", "lib:test"}, plan.IDs())

	plan, err = scheduler.BuildPlan(ws, g, []string{"build"}, nil)
	require.NoError(t, err)
	assert.Len(t, plan.Nodes, 4)

	_, err = scheduler.BuildPlan(ws, g, []string{"deploy"}, []string{"app"})
	assert.ErrorContains(t, err, `project app has no task "deploy" (declared: build, test)`)
	_, err = scheduler.BuildPlan(ws, g, []string{"deploy"}, nil)
	assert.ErrorContains(t, err, `no project declares task "deploy"`)
	_, err = scheduler.BuildPlan(ws, g, []string{"build"}, []string{"nope"})
	assert.ErrorContains(t, err, `unknown project "nope"`)
}

func TestBuildPlanRejectsTaskCycle(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"garmi.yaml":       "version: 1\ndiscovery: [\"p/*\"]\n",
		"p/a/project.yaml": "name: a\ntasks:\n  x: {executor: copy, dependsOn: [y]}\n  y: {executor: copy, dependsOn: [x]}\n",
	})
	ws, err := workspace.Load(root)
	require.NoError(t, err)
	g, err := workspace.NewGraph(ws)
	require.NoError(t, err)
	_, err = scheduler.BuildPlan(ws, g, []string{"x"}, nil)
	var ce *scheduler.TaskCycleError
	require.ErrorAs(t, err, &ce)
	assert.EqualError(t, err, "task dependency cycle: a:x -> a:y -> a:x")
}

func TestRunOrderParallelismAndCaching(t *testing.T) {
	ws, g := fixture(t)
	exec := &copyExec{}
	cache := scheduler.NewMemoryCache()
	var out bytes.Buffer
	s := newScheduler(exec, cache, map[string]string{"BUILD_MODE": "release"})
	s.Out = &out
	plan, err := scheduler.BuildPlan(ws, g, []string{"build"}, nil)
	require.NoError(t, err)

	sum, err := s.Run(context.Background(), plan)
	require.NoError(t, err)
	require.False(t, sum.Failed())
	assert.Equal(t, 4, sum.Count(scheduler.StatusSuccess))
	idx := func(id string) int {
		for i, o := range exec.order {
			if o == id {
				return i
			}
		}
		return -1
	}
	assert.Less(t, idx("util:build"), idx("lib:build"))
	assert.Less(t, idx("lib:build"), idx("app:build"))
	assert.GreaterOrEqual(t, atomic.LoadInt32(&exec.maxConc), int32(2), "util and other run concurrently")
	assert.Contains(t, out.String(), "app:build | built app")
	for _, r := range sum.Results {
		assert.Positive(t, r.Duration, "durations come from the injected clock")
		assert.Zero(t, r.Duration%time.Second, "fake clock ticks in whole seconds")
	}

	// Second run: all cache hits, outputs restored even if deleted.
	require.NoError(t, os.RemoveAll(filepath.Join(ws.Root, "p/app/dist")))
	sum2, err := s.Run(context.Background(), plan)
	require.NoError(t, err)
	assert.Equal(t, 4, sum2.Count(scheduler.StatusCacheHit))
	data, err := os.ReadFile(filepath.Join(ws.Root, "p/app/dist/out.txt"))
	require.NoError(t, err)
	assert.Equal(t, "app", string(data))
	assert.Equal(t, int32(4), exec.runs.Load())

	// Changing a dependency's source invalidates it and its dependents only.
	write(t, ws.Root, map[string]string{"p/lib/src/a.txt": "lib2"})
	sum3, err := s.Run(context.Background(), plan)
	require.NoError(t, err)
	assert.Equal(t, map[string]scheduler.Status{
		"util:build": scheduler.StatusCacheHit, "other:build": scheduler.StatusCacheHit,
		"lib:build": scheduler.StatusSuccess, "app:build": scheduler.StatusSuccess,
	}, statuses(sum3))

	// SkipCache re-executes everything.
	s.SkipCache = true
	sum4, err := s.Run(context.Background(), plan)
	require.NoError(t, err)
	assert.Equal(t, 4, sum4.Count(scheduler.StatusSuccess))
}

func TestKeyDependsOnEnvAndGlobalInputs(t *testing.T) {
	ws, g := fixture(t)
	plan, err := scheduler.BuildPlan(ws, g, []string{"build"}, []string{"util"})
	require.NoError(t, err)
	keyOf := func(env map[string]string) string {
		s := newScheduler(&copyExec{}, scheduler.NewMemoryCache(), env)
		sum, err := s.Run(context.Background(), plan)
		require.NoError(t, err)
		return sum.Results[0].Key
	}
	k1 := keyOf(map[string]string{"BUILD_MODE": "release"})
	assert.Equal(t, k1, keyOf(map[string]string{"BUILD_MODE": "release", "UNDECLARED": "x"}), "undeclared env is ignored")
	assert.NotEqual(t, k1, keyOf(map[string]string{"BUILD_MODE": "debug"}))
	assert.NotEqual(t, k1, keyOf(nil), "unset differs from set")
	write(t, ws.Root, map[string]string{"global.cfg": "v2"})
	assert.NotEqual(t, k1, keyOf(map[string]string{"BUILD_MODE": "release"}), "globalInputs are hashed")
	write(t, ws.Root, map[string]string{"global.cfg": "v1"})
	assert.Equal(t, k1, keyOf(map[string]string{"BUILD_MODE": "release"}))
	write(t, ws.Root, map[string]string{"p/util/dist/junk": "x", "p/util/README": "not an input"})
	assert.Equal(t, k1, keyOf(map[string]string{"BUILD_MODE": "release"}), "outputs and non-inputs are not hashed")
}

func TestComputeKeyIsOrderIndependent(t *testing.T) {
	a := scheduler.KeyInput{Project: "p", Task: "build", Env: map[string]string{"A": "1", "B": "2"},
		Inputs: []scheduler.FileHash{{Path: "x", Hash: "1"}, {Path: "y", Hash: "2"}}, Upstream: []string{"k1", "k2"}}
	b := scheduler.KeyInput{Project: "p", Task: "build", Env: map[string]string{"B": "2", "A": "1"},
		Inputs: []scheduler.FileHash{{Path: "y", Hash: "2"}, {Path: "x", Hash: "1"}}, Upstream: []string{"k2", "k1"}}
	assert.Equal(t, scheduler.ComputeKey(a), scheduler.ComputeKey(b))
	assert.Len(t, scheduler.ComputeKey(a), 64)
	b.Inputs[0].Hash = "3"
	assert.NotEqual(t, scheduler.ComputeKey(a), scheduler.ComputeKey(b))
}

func TestFailureSkipsDependentsButNotIndependents(t *testing.T) {
	ws, g := fixture(t)
	exec := &copyExec{fail: map[string]bool{"lib:build": true}}
	s := newScheduler(exec, scheduler.NewMemoryCache(), nil)
	plan, err := scheduler.BuildPlan(ws, g, []string{"build"}, nil)
	require.NoError(t, err)
	sum, err := s.Run(context.Background(), plan)
	require.NoError(t, err)
	assert.True(t, sum.Failed())
	assert.Equal(t, map[string]scheduler.Status{
		"util:build": scheduler.StatusSuccess, "other:build": scheduler.StatusSuccess,
		"lib:build": scheduler.StatusFailed, "app:build": scheduler.StatusSkipped,
	}, statuses(sum))
}

func TestPrepareErrorWithFake(t *testing.T) {
	ws, g := fixture(t)
	m := &schedulertest.FakeExecutor{
		ExecName: "copy",
		PrepareFunc: func(context.Context, *scheduler.Task) (scheduler.Invocation, error) {
			return scheduler.Invocation{}, errors.New("missing option main")
		},
	}
	s := newScheduler(m, scheduler.NewMemoryCache(), nil)
	plan, err := scheduler.BuildPlan(ws, g, []string{"build"}, []string{"util"})
	require.NoError(t, err)
	sum, err := s.Run(context.Background(), plan)
	require.NoError(t, err)
	require.Equal(t, scheduler.StatusFailed, sum.Results[0].Status)
	assert.EqualError(t, sum.Results[0].Err, "missing option main")
	prepare, execute := m.Calls()
	assert.Equal(t, 1, prepare)
	assert.Equal(t, 0, execute, "Execute must not run when Prepare fails")
}

func TestUnknownExecutor(t *testing.T) {
	ws, g := fixture(t)
	s := newScheduler(&copyExec{}, nil, nil)
	s.Executors = scheduler.NewRegistry()
	plan, err := scheduler.BuildPlan(ws, g, []string{"build"}, []string{"util"})
	require.NoError(t, err)
	sum, err := s.Run(context.Background(), plan)
	require.NoError(t, err)
	assert.ErrorContains(t, sum.Results[0].Err, `unknown executor "copy"`)
}

func TestVerify(t *testing.T) {
	ws, g := fixture(t)
	plan, err := scheduler.BuildPlan(ws, g, []string{"build"}, nil)
	require.NoError(t, err)

	s := newScheduler(&copyExec{}, scheduler.NewMemoryCache(), nil)
	rep, err := s.Verify(context.Background(), plan, 0, rand.New(rand.NewSource(1)))
	require.NoError(t, err)
	assert.Empty(t, rep.Defects)
	assert.Len(t, rep.Checked, 4)

	rep, err = s.Verify(context.Background(), plan, 2, rand.New(rand.NewSource(1)))
	require.NoError(t, err)
	assert.Len(t, rep.Checked, 2)

	bad := newScheduler(&copyExec{nondeterministic: true}, scheduler.NewMemoryCache(), nil)
	rep, err = bad.Verify(context.Background(), plan, 0, nil)
	require.NoError(t, err)
	require.Len(t, rep.Defects, 4)
	assert.Contains(t, rep.Defects[0].Reason, "dist/out.txt: content differs")
}

func TestLocalCacheRoundTrip(t *testing.T) {
	c := scheduler.NewLocalCache(t.TempDir())
	ctx := context.Background()
	key := strings.Repeat("ab", 32)
	_, err := c.Get(ctx, key)
	assert.ErrorIs(t, err, scheduler.ErrCacheMiss)
	_, err = c.Get(ctx, "../../etc")
	assert.ErrorContains(t, err, "invalid cache key")

	data := []byte("binary")
	e := &scheduler.Entry{Key: key, Project: "p", Task: "build", Logs: []byte("log\n"),
		Outputs:   []scheduler.OutputFile{{Path: "dist/app", Mode: 0o755, Data: data, Hash: sha(data)}},
		CreatedAt: time.Unix(10, 0).UTC()}
	require.NoError(t, c.Put(ctx, e))
	got, err := c.Get(ctx, key)
	require.NoError(t, err)
	assert.Equal(t, "log\n", string(got.Logs))
	assert.Equal(t, data, got.Outputs[0].Data)
	assert.Equal(t, os.FileMode(0o755), got.Outputs[0].Mode)

	list, err := c.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Positive(t, list[0].DiskBytes)

	// Tampering is detected.
	require.NoError(t, os.WriteFile(filepath.Join(c.Dir, "entries", key, "files", "dist", "app"), []byte("evil"), 0o644))
	_, err = c.Get(ctx, key)
	assert.ErrorContains(t, err, "does not match its hash")

	require.NoError(t, c.Clean(ctx))
	list, err = c.List(ctx)
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestRemoteStubs(t *testing.T) {
	assert.Nil(t, scheduler.NewRemote(workspace.RemoteConfig{}))
	for _, kind := range []string{"s3", "gcs"} {
		r := scheduler.NewRemote(workspace.RemoteConfig{Kind: kind, URL: "https://x"})
		_, err := r.Get(context.Background(), "k")
		assert.ErrorIs(t, err, scheduler.ErrRemoteCacheNotConfigured)
		assert.ErrorIs(t, r.Put(context.Background(), &scheduler.Entry{}), scheduler.ErrRemoteCacheNotConfigured)
	}
}

func sha(b []byte) string {
	return scheduler.HashBytes(b)
}
