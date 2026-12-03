package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Keys computes the current cache key of every node without executing
// anything (executors' Prepare still runs, e.g. `go env`).
func (s *Scheduler) Keys(ctx context.Context, plan *Plan) (map[string]string, error) {
	s.defaults()
	h := NewHasher()
	keys := map[*Node]string{}
	var key func(n *Node) (string, error)
	key = func(n *Node) (string, error) {
		if k, ok := keys[n]; ok {
			return k, nil
		}
		var upstream []string
		for _, d := range n.Deps {
			k, err := key(d)
			if err != nil {
				return "", err
			}
			upstream = append(upstream, k)
		}
		exec, err := s.Executors.Get(n.Task.Config.Executor)
		if err != nil {
			return "", err
		}
		inv, err := exec.Prepare(ctx, n.Task)
		if err != nil {
			return "", fmt.Errorf("%s: %w", n.ID(), err)
		}
		k, err := s.Key(n, inv, upstream, h)
		if err != nil {
			return "", fmt.Errorf("%s: %w", n.ID(), err)
		}
		keys[n] = k
		return k, nil
	}
	out := map[string]string{}
	for _, n := range plan.Nodes {
		k, err := key(n)
		if err != nil {
			return nil, err
		}
		out[n.ID()] = k
	}
	return out, nil
}

// TaskCacheState is whether a task's current key is in the cache.
type TaskCacheState struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	Hit       bool   `json:"hit"`
	Cacheable bool   `json:"cacheable"`
}

// CacheStates reports hit or miss for every node's current key.
func (s *Scheduler) CacheStates(ctx context.Context, plan *Plan) ([]TaskCacheState, error) {
	keys, err := s.Keys(ctx, plan)
	if err != nil {
		return nil, err
	}
	var out []TaskCacheState
	for _, n := range plan.Nodes {
		st := TaskCacheState{ID: n.ID(), Key: keys[n.ID()], Cacheable: n.Task.Config.Cacheable()}
		if st.Cacheable {
			_, err := s.Cache.Get(ctx, st.Key)
			switch {
			case err == nil:
				st.Hit = true
			case !errors.Is(err, ErrCacheMiss):
				return nil, err
			}
		}
		out = append(out, st)
	}
	return out, nil
}

// Stats are cumulative run statistics stored next to the local cache.
type Stats struct {
	Runs    int       `json:"runs"`
	Hits    int       `json:"hits"`
	Misses  int       `json:"misses"`
	LastRun time.Time `json:"lastRun"`
}

// HitRate is hits / (hits + misses), in percent.
func (s Stats) HitRate() float64 {
	if s.Hits+s.Misses == 0 {
		return 0
	}
	return 100 * float64(s.Hits) / float64(s.Hits+s.Misses)
}

func statsPath(dir string) string { return filepath.Join(dir, "stats.json") }

// ReadStats reads the statistics of the cache in dir.
func ReadStats(dir string) Stats {
	var s Stats
	if b, err := os.ReadFile(statsPath(dir)); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

// RecordStats adds one run's hits and misses.
func RecordStats(dir string, hits, misses int) {
	s := ReadStats(dir)
	s.Runs++
	s.Hits += hits
	s.Misses += misses
	s.LastRun = time.Now().UTC()
	if b, err := json.MarshalIndent(s, "", "  "); err == nil {
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(statsPath(dir), b, 0o644)
	}
}
