package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/fessalonline/garmi/internal/cli/command"
	"github.com/fessalonline/garmi/internal/executors"
	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/workspace"
)

func newRunCommand(g *globals) *command.Command {
	var skipCache, watch, affected, noTypecheck bool
	var parallel int
	var base string
	cmd := &command.Command{
		Use:   "run <task> [project...]",
		Short: "Run a task (build, test, ssr, graphql, typecheck, serve, ...) across projects",
		Long: `Run executes a task in every project that declares it in project.yaml (or only
in the projects listed), after the tasks it dependsOn, in topological order with
runtime.NumCPU() parallelism and the content-addressed cache.`,
		Example: `  garmi run build
  garmi run test api --skip-cache
  garmi run test --watch
  garmi run build --affected --base main`,
		Args: command.MinimumNArgs(1),
		RunE: func(cmd *command.Command, args []string) error {
			ws, gr, err := g.loadGraph()
			if err != nil {
				return err
			}
			if noTypecheck {
				// Executors read it; it is also part of the typecheck cache key.
				_ = os.Setenv(executors.NoTypecheckEnv, "1")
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
			// Ctrl-C / SIGTERM cancel running tasks (and stop dev servers cleanly).
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			cmd.SetContext(ctx)
			if !watch {
				return runOnce(cmd, ws, s, plan, g)
			}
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
	cmd.Flags().BoolVar(&noTypecheck, "no-typecheck", false, "skip TypeScript checking (e.g. when TypeScript 7.1 is not installed)")
	return cmd
}

func newScheduler(g *globals, ws *workspace.Workspace, cmd *command.Command, parallel int, skipCache bool) *scheduler.Scheduler {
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

func runOnce(cmd *command.Command, ws *workspace.Workspace, s *scheduler.Scheduler, plan *scheduler.Plan, g *globals) error {
	start := time.Now()
	sum, err := s.Run(cmd.Context(), plan)
	if err != nil {
		return err
	}
	hits, ran := sum.Count(scheduler.StatusCacheHit), sum.Count(scheduler.StatusSuccess)
	failed, skipped := sum.Count(scheduler.StatusFailed), sum.Count(scheduler.StatusSkipped)
	scheduler.RecordStats(g.cacheDir(ws), hits, ran+failed)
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
