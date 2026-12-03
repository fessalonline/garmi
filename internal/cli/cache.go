package cli

import (
	"fmt"
	"math/rand"
	"time"

	"github.com/spf13/cobra"

	"github.com/mfessal/garmi/internal/scheduler"
)

func newCacheCommand(g *globals) *cobra.Command {
	cmd := &cobra.Command{Use: "cache", Short: "Inspect, clean and verify the task cache"}
	cmd.AddCommand(&cobra.Command{
		Use:   "stats",
		Short: "Show cache size and hit rate",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws, err := g.load()
			if err != nil {
				return err
			}
			dir := g.cacheDir(ws)
			c := scheduler.NewLocalCache(dir)
			entries, err := c.List(cmd.Context())
			if err != nil {
				return err
			}
			st := readStats(dir)
			w := out(cmd)
			fmt.Fprintf(w, "cache dir:   %s\n", dir)
			fmt.Fprintf(w, "entries:     %d\n", len(entries))
			fmt.Fprintf(w, "disk usage:  %s\n", humanBytes(c.DiskUsage()))
			total := st.Hits + st.Misses
			rate := 0.0
			if total > 0 {
				rate = 100 * float64(st.Hits) / float64(total)
			}
			fmt.Fprintf(w, "runs:        %d\n", st.Runs)
			fmt.Fprintf(w, "hits/misses: %d/%d (%.0f%% hit rate)\n", st.Hits, st.Misses, rate)
			if !st.LastRun.IsZero() {
				fmt.Fprintf(w, "last run:    %s\n", st.LastRun.Format(time.RFC3339))
			}
			per := map[string]int{}
			for _, e := range entries {
				per[e.Project+":"+e.Task]++
			}
			for _, k := range sortedMapKeys(per) {
				fmt.Fprintf(w, "  %-30s %d entr%s\n", k, per[k], map[bool]string{true: "y", false: "ies"}[per[k] == 1])
			}
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "clean",
		Short: "Delete the local cache",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ws, err := g.load()
			if err != nil {
				return err
			}
			dir := g.cacheDir(ws)
			if err := scheduler.NewLocalCache(dir).Clean(cmd.Context()); err != nil {
				return err
			}
			fmt.Fprintf(out(cmd), "removed %s\n", dir)
			return nil
		},
	})
	var tasks []string
	var sample int
	var seed int64
	verify := &cobra.Command{
		Use:   "verify [project...]",
		Short: "Detect cache defects by re-running sampled tasks and comparing outputs",
		Long: `Verify runs the tasks normally (filling the cache), then re-executes a sample of
cached tasks with the cache bypassed (--skip-cache) and compares their outputs
with the cached entries. Differences indicate non-hermetic tasks: undeclared
inputs or non-deterministic outputs.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, gr, err := g.loadGraph()
			if err != nil {
				return err
			}
			if len(tasks) == 0 {
				for _, t := range []string{"build", "test"} {
					for _, p := range ws.Projects {
						if _, ok := p.Config.Tasks[t]; ok {
							tasks = append(tasks, t)
							break
						}
					}
				}
			}
			plan, err := scheduler.BuildPlan(ws, gr, tasks, args)
			if err != nil {
				return err
			}
			s := newScheduler(g, ws, cmd, 0, false)
			rep, err := s.Verify(cmd.Context(), plan, sample, rand.New(rand.NewSource(seed)))
			if err != nil {
				return err
			}
			w := out(cmd)
			fmt.Fprintf(w, "\nverified %d cached task(s): %s\n", len(rep.Checked), joinOrNone(rep.Checked))
			if len(rep.Uncached) > 0 {
				fmt.Fprintf(w, "not cached (skipped): %s\n", joinOrNone(rep.Uncached))
			}
			if len(rep.Defects) > 0 {
				for _, d := range rep.Defects {
					fmt.Fprintf(cmd.ErrOrStderr(), "DEFECT %s (key %s): %s\n", d.ID, d.Key[:12], d.Reason)
				}
				return failf("%d cache defect(s) found", len(rep.Defects))
			}
			fmt.Fprintln(w, "no cache defects")
			return nil
		},
	}
	verify.Flags().StringSliceVar(&tasks, "task", nil, "tasks to verify (default: build and test)")
	verify.Flags().IntVar(&sample, "sample", 0, "number of cached tasks to re-run (0 = all)")
	verify.Flags().Int64Var(&seed, "seed", 1, "random seed for sampling")
	cmd.AddCommand(verify)
	return cmd
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func joinOrNone(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	out := s[0]
	for _, x := range s[1:] {
		out += ", " + x
	}
	return out
}
