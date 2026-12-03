package scheduler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fessalonline/garmi/internal/workspace"
)

// ErrCacheMiss is returned by Cache.Get when no entry exists.
var ErrCacheMiss = errors.New("cache miss")

// ErrRemoteCacheNotConfigured is returned by the remote cache backends, which
// are interfaces with stubbed S3/GCS implementations for now.
var ErrRemoteCacheNotConfigured = errors.New("remote cache not configured: the S3/GCS backends are not implemented yet; remove `cache.remote` from garmi.yaml to use the local cache only")

// OutputFile is a cached output, relative to the project root.
type OutputFile struct {
	Path string      `json:"path"`
	Mode fs.FileMode `json:"mode"`
	Data []byte      `json:"-"`
	Hash string      `json:"sha256"`
}

// Entry is a cached task result. Only successful runs are cached.
type Entry struct {
	Key       string        `json:"key"`
	Project   string        `json:"project"`
	Task      string        `json:"task"`
	Logs      []byte        `json:"-"`
	Outputs   []OutputFile  `json:"outputs"`
	CreatedAt time.Time     `json:"createdAt"`
	Duration  time.Duration `json:"duration"`
	// DiskBytes is set by List on disk-backed caches.
	DiskBytes int64 `json:"-"`
}

// Size returns the bytes held by the entry.
func (e *Entry) Size() int64 {
	n := int64(len(e.Logs))
	for _, o := range e.Outputs {
		n += int64(len(o.Data))
	}
	return n
}

// Cache stores task results by key.
type Cache interface {
	Get(ctx context.Context, key string) (*Entry, error)
	Put(ctx context.Context, e *Entry) error
	// List returns entry metadata (without logs or output data).
	List(ctx context.Context) ([]*Entry, error)
	Clean(ctx context.Context) error
}

// --- Key computation -------------------------------------------------------

// KeyInput is everything that determines a task's result.
type KeyInput struct {
	Project      string            `json:"project"`
	Task         string            `json:"task"`
	Executor     string            `json:"executor"`
	Invocation   Invocation        `json:"invocation"`
	Env          map[string]string `json:"env"`
	Inputs       []FileHash        `json:"inputs"`
	GlobalInputs []FileHash        `json:"globalInputs"`
	// Upstream are the keys of tasks this task depends on.
	Upstream []string `json:"upstream"`
	// DepSources fingerprint the sources of every transitive project dependency.
	DepSources []FileHash `json:"depSources"`
}

// FileHash is a file path with the SHA-256 of its content.
type FileHash struct {
	Path string `json:"path"`
	Hash string `json:"sha256"`
}

// keyVersion changes whenever the key format changes.
const keyVersion = "garmi-cache-v1"

// ComputeKey returns the SHA-256 cache key of k. Slices are sorted so the key
// does not depend on discovery order.
func ComputeKey(k KeyInput) string {
	sortHashes(k.Inputs)
	sortHashes(k.GlobalInputs)
	sortHashes(k.DepSources)
	sort.Strings(k.Upstream)
	data, err := json.Marshal(k) // map keys are sorted by encoding/json
	if err != nil {
		panic(err) // KeyInput contains only marshalable types
	}
	sum := sha256.Sum256(append([]byte(keyVersion+"\n"), data...))
	return hex.EncodeToString(sum[:])
}

func sortHashes(h []FileHash) {
	sort.Slice(h, func(i, j int) bool { return h[i].Path < h[j].Path })
}

// Hasher hashes files, memoizing by absolute path for one run.
type Hasher struct {
	mu   sync.Mutex
	memo map[string]string
}

// NewHasher returns an empty Hasher.
func NewHasher() *Hasher { return &Hasher{memo: map[string]string{}} }

// HashGlobs hashes files under root matching patterns. Paths in the result
// are prefixed with prefix (to keep workspace-relative names unique).
func (h *Hasher) HashGlobs(root, prefix string, patterns []string) ([]FileHash, error) {
	files, err := workspace.Glob(root, patterns)
	if err != nil {
		return nil, err
	}
	out := make([]FileHash, 0, len(files))
	for _, f := range files {
		sum, err := h.HashFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		out = append(out, FileHash{Path: joinSlash(prefix, f), Hash: sum})
	}
	return out, nil
}

// HashFile returns the hex SHA-256 of a file's content.
func (h *Hasher) HashFile(path string) (string, error) {
	h.mu.Lock()
	if s, ok := h.memo[path]; ok {
		h.mu.Unlock()
		return s, nil
	}
	h.mu.Unlock()
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	s := hex.EncodeToString(sum.Sum(nil))
	h.mu.Lock()
	h.memo[path] = s
	h.mu.Unlock()
	return s, nil
}

func joinSlash(prefix, p string) string {
	if prefix == "" || prefix == "." {
		return p
	}
	return prefix + "/" + p
}

// HashBytes returns the hex SHA-256 of b.
func HashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// --- Output capture and restore -------------------------------------------

// CollectOutputs reads files matching patterns under projectDir.
func CollectOutputs(projectDir string, patterns []string) ([]OutputFile, error) {
	files, err := workspace.Glob(projectDir, patterns)
	if err != nil {
		return nil, err
	}
	out := make([]OutputFile, 0, len(files))
	for _, f := range files {
		p := filepath.Join(projectDir, filepath.FromSlash(f))
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		out = append(out, OutputFile{Path: f, Mode: info.Mode().Perm(), Data: data, Hash: HashBytes(data)})
	}
	return out, nil
}

// RestoreOutputs writes cached outputs back into projectDir.
func RestoreOutputs(projectDir string, outputs []OutputFile) error {
	for _, o := range outputs {
		p := filepath.Join(projectDir, filepath.FromSlash(o.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, o.Data, o.Mode|0o200); err != nil {
			return err
		}
		if err := os.Chmod(p, o.Mode); err != nil {
			return err
		}
	}
	return nil
}

// --- In-memory cache (tests) ----------------------------------------------

// MemoryCache is a Cache held in memory.
type MemoryCache struct {
	mu sync.Mutex
	m  map[string]*Entry
}

// NewMemoryCache returns an empty MemoryCache.
func NewMemoryCache() *MemoryCache { return &MemoryCache{m: map[string]*Entry{}} }

// Get implements Cache.
func (c *MemoryCache) Get(_ context.Context, key string) (*Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok {
		return nil, ErrCacheMiss
	}
	cp := *e
	return &cp, nil
}

// Put implements Cache.
func (c *MemoryCache) Put(_ context.Context, e *Entry) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := *e
	c.m[e.Key] = &cp
	return nil
}

// List implements Cache.
func (c *MemoryCache) List(context.Context) ([]*Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*Entry
	for _, e := range c.m {
		cp := *e
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// Clean implements Cache.
func (c *MemoryCache) Clean(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m = map[string]*Entry{}
	return nil
}

// --- Local disk cache ------------------------------------------------------

// LocalCache stores entries under Dir as <key>/{meta.json,logs,files/...}.
type LocalCache struct {
	Dir string
}

// NewLocalCache returns a LocalCache rooted at dir.
func NewLocalCache(dir string) *LocalCache { return &LocalCache{Dir: dir} }

func (c *LocalCache) entryDir(key string) (string, error) {
	if len(key) != 64 || strings.Trim(key, "0123456789abcdef") != "" {
		return "", fmt.Errorf("invalid cache key %q", key)
	}
	return filepath.Join(c.Dir, "entries", key), nil
}

// Get implements Cache.
func (c *LocalCache) Get(_ context.Context, key string) (*Entry, error) {
	dir, err := c.entryDir(key)
	if err != nil {
		return nil, err
	}
	meta, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrCacheMiss
	}
	if err != nil {
		return nil, err
	}
	var e Entry
	if err := json.Unmarshal(meta, &e); err != nil {
		return nil, fmt.Errorf("corrupt cache entry %s: %w", key, err)
	}
	if e.Logs, err = os.ReadFile(filepath.Join(dir, "logs")); err != nil {
		return nil, err
	}
	for i := range e.Outputs {
		o := &e.Outputs[i]
		if o.Data, err = os.ReadFile(filepath.Join(dir, "files", filepath.FromSlash(o.Path))); err != nil {
			return nil, fmt.Errorf("corrupt cache entry %s: %w", key, err)
		}
		if HashBytes(o.Data) != o.Hash {
			return nil, fmt.Errorf("corrupt cache entry %s: %s does not match its hash", key, o.Path)
		}
	}
	return &e, nil
}

// Put implements Cache. Entries are written to a temporary directory and
// renamed into place so readers never see partial entries.
func (c *LocalCache) Put(_ context.Context, e *Entry) error {
	dir, err := c.entryDir(e.Key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(c.Dir, "tmp"), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Join(c.Dir, "tmp"), e.Key[:12]+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, o := range e.Outputs {
		p := filepath.Join(tmp, "files", filepath.FromSlash(o.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, o.Data, 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, "logs"), e.Logs, 0o644); err != nil {
		return err
	}
	meta, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, "meta.json"), meta, 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	_ = os.RemoveAll(dir)
	return os.Rename(tmp, dir)
}

// List implements Cache.
func (c *LocalCache) List(context.Context) ([]*Entry, error) {
	ents, err := os.ReadDir(filepath.Join(c.Dir, "entries"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Entry
	for _, d := range ents {
		dir := filepath.Join(c.Dir, "entries", d.Name())
		meta, err := os.ReadFile(filepath.Join(dir, "meta.json"))
		if err != nil {
			continue
		}
		var e Entry
		if json.Unmarshal(meta, &e) != nil {
			continue
		}
		e.DiskBytes = dirSize(dir)
		out = append(out, &e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// DiskUsage returns the bytes used by the cache directory.
func (c *LocalCache) DiskUsage() int64 { return dirSize(filepath.Join(c.Dir, "entries")) }

func dirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

// Clean implements Cache.
func (c *LocalCache) Clean(context.Context) error { return os.RemoveAll(c.Dir) }

// --- Remote cache ------------------------------------------------------------

// NewRemote returns the remote backend for cfg, or nil when none is configured.
func NewRemote(cfg workspace.RemoteConfig) Cache {
	switch cfg.Kind {
	case "s3":
		return &S3Cache{URL: cfg.URL}
	case "gcs":
		return &GCSCache{URL: cfg.URL}
	}
	return nil
}

// S3Cache is the S3 remote cache backend (stub).
type S3Cache struct{ URL string }

// GCSCache is the Google Cloud Storage remote cache backend (stub).
type GCSCache struct{ URL string }

func (*S3Cache) Get(context.Context, string) (*Entry, error) { return nil, ErrRemoteCacheNotConfigured }
func (*S3Cache) Put(context.Context, *Entry) error           { return ErrRemoteCacheNotConfigured }
func (*S3Cache) List(context.Context) ([]*Entry, error)      { return nil, ErrRemoteCacheNotConfigured }
func (*S3Cache) Clean(context.Context) error                 { return ErrRemoteCacheNotConfigured }

func (*GCSCache) Get(context.Context, string) (*Entry, error) {
	return nil, ErrRemoteCacheNotConfigured
}
func (*GCSCache) Put(context.Context, *Entry) error      { return ErrRemoteCacheNotConfigured }
func (*GCSCache) List(context.Context) ([]*Entry, error) { return nil, ErrRemoteCacheNotConfigured }
func (*GCSCache) Clean(context.Context) error            { return ErrRemoteCacheNotConfigured }
