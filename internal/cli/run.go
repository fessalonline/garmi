package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/mfessal/garmi/internal/executors"
	"github.com/mfessal/garmi/internal/scheduler"
	"github.com/mfessal/garmi/internal/workspace"
)

func newRunCommand(g *globals) *cobra.Command {
	var skipCache, watch, affected bool
	var parallel int
	var base string
	cmd := &cobra.Command{
		Use:   "run <task> [project...]",
		Short: "Run a task (build, test, ssr, graphql, typecheck, serve, ...) across projects",
		Long: `Run executes a task in every project that declares it in project.yaml (or only
in the projects listed), after the tasks it dependsOn, in topological order with
runtime.NumCPU() parallelism and the content-addressed cache.`,
		Example: `  garmi run build
  garmi run test api --skip-cache
  garmi run test --watch
  garmi run build --affected --base main`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, gr, err := g.loadGraph()
			if err != nil {
				return err
			}
			task, projects := args[0], args[1:]
			if affected {
				changed, err := workspace.GitChanges(cmd.Context(), nil, ws.Root, base)
				if err != nil {
					return err
				}
				for _, a := range workspace.ComputeAffected(ws, gr, changed) {
					p, _ := ws.Project(a.Project)
					if _, ok := p.Config.Tasks[task]; ok {
						projects = append(projects, a.Project)
					}
				}
				if len(projects) == 0 {
					fmt.Fprintf(out(cmd), "no affected project declares task %q\n", task)
					return nil
				}
			}
			plan, err := scheduler.BuildPlan(ws, gr, []string{task}, projects)
			if err != nil {
				return err
			}
			s := newScheduler(g, ws, cmd, parallel, skipCache)
			if !watch {
				return runOnce(cmd, ws, s, plan, g)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			var dirs []string
			for _, n := range plan.Nodes {
				dirs = append(dirs, n.Task.Project.Dir)
			}
			fmt.Fprintln(out(cmd), "watching for changes (Ctrl-C to stop)")
			return executors.Watch(ctx, dirs, []string{"**", "!dist/**"}, 500*time.Millisecond, func(ctx context.Context) error {
				err := runOnce(cmd, ws, s, plan, g)
				if err != nil {
					fmt.Fprintln(cmd.ErrOrStderr(), err)
				}
				return err
			})
		},
	}
	cmd.Flags().BoolVar(&skipCache, "skip-cache", false, "ignore cached results (results are still stored)")
	cmd.Flags().IntVar(&parallel, "parallel", 0, "maximum concurrent tasks (default: garmi.yaml parallel, auto = NumCPU)")
	cmd.Flags().BoolVar(&watch, "watch", false, "re-run when project files change")
	cmd.Flags().BoolVar(&affected, "affected", false, "only run in projects affected by changes since --base")
	cmd.Flags().StringVar(&base, "base", "main", "base git ref for --affected")
	return cmd
}

func newScheduler(g *globals, ws *workspace.Workspace, cmd *cobra.Command, parallel int, skipCache bool) *scheduler.Scheduler {
	if parallel <= 0 {
		parallel = ws.Config.Parallel.Workers()
	}
	if remote := scheduler.NewRemote(ws.Config.Cache.Remote); remote != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %v\n", scheduler.ErrRemoteCacheNotConfigured)
	}
	return &scheduler.Scheduler{
		Executors: executors.Default(),
		Cache:     scheduler.NewLocalCache(g.cacheDir(ws)),
		Parallel:  parallel,
		SkipCache: skipCache,
		Out:       out(cmd),
	}
}

func runOnce(cmd *cobra.Command, ws *workspace.Workspace, s *scheduler.Scheduler, plan *scheduler.Plan, g *globals) error {
	start := time.Now()
	sum, err := s.Run(cmd.Context(), plan)
	if err != nil {
		return err
	}
	hits, ran := sum.Count(scheduler.StatusCacheHit), sum.Count(scheduler.StatusSuccess)
	failed, skipped := sum.Count(scheduler.StatusFailed), sum.Count(scheduler.StatusSkipped)
	recordStats(g.cacheDir(ws), hits, ran+failed)
	fmt.Fprintf(out(cmd), "\n%d task(s): %d succeeded, %d from cache, %d failed, %d skipped (%s)\n",
		len(sum.Results), ran, hits, failed, skipped, time.Since(start).Round(time.Millisecond))
	if sum.Failed() {
		for _, r := range sum.Results {
			if r.Status == scheduler.StatusFailed || r.Status == scheduler.StatusSkipped {
				fmt.Fprintf(cmd.ErrOrStderr(), "  %s %s: %v\n", r.Status, r.ID, r.Err)
			}
		}
		return failf("run failed")
	}
	return nil
}

// Stats are cumulative cache statistics stored next to the cache.
type Stats struct {
	Runs    int       `json:"runs"`
	Hits    int       `json:"hits"`
	Misses  int       `json:"misses"`
	LastRun time.Time `json:"lastRun"`
}

func statsPath(dir string) string { return filepath.Join(dir, "stats.json") }

func readStats(dir string) Stats {
	var s Stats
	if b, err := os.ReadFile(statsPath(dir)); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func recordStats(dir string, hits, misses int) {
	s := readStats(dir)
	s.Runs++
	s.Hits += hits
	s.Misses += misses
	s.LastRun = time.Now().UTC()
	if b, err := json.MarshalIndent(s, "", "  "); err == nil {
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(statsPath(dir), b, 0o644)
	}
}
