package mvc

import (
	"bufio"
	"fmt"
	"hash/fnv"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/fessalonline/garmi/pkg/routing"
)

// DataFunc supplies template variables for a request to a page. Returning an
// error renders a 500.
type DataFunc func(r *http.Request, p *Page) (map[string]any, error)

// Register adds a GET route for every page. Responses are streamed: the
// writer is flushed as the template renders, so large pages are sent with
// Transfer-Encoding: chunked. With Options.Reload the pages are served by
// one fallback handler that reloads changed files and matches routes itself.
func (v *Views) Register(r *routing.Router, data DataFunc) error {
	if err := registerIslands(r, v.opts.Islands); err != nil {
		return err
	}
	if v.opts.Reload {
		rl := &reloader{views: v, data: data}
		rl.fingerprint, _ = fingerprint(v.fsys, v.opts)
		return r.Fallback(rl)
	}
	for _, p := range v.Pages {
		if err := r.Handle(http.MethodGet, p.Route, v.Handler(p, data)); err != nil {
			return err
		}
	}
	return nil
}

// Handler renders one page.
func (v *Views) Handler(p *Page, data DataFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vars := map[string]any{}
		if data != nil {
			d, err := data(r, p)
			if err != nil {
				slog.ErrorContext(r.Context(), "page data", "page", p.File, "err", err)
				http.Error(w, "internal server error", http.StatusInternalServerError)
				return
			}
			vars = d
		}
		if _, ok := vars[IslandVar]; !ok {
			ir := &islandRenderer{page: p}
			vars[IslandVar] = IslandFunc(ir.render)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fw := &flushWriter{w: w}
		bw := bufio.NewWriterSize(fw, 4096)
		if err := p.Template.Render(r.Context(), bw, vars); err != nil {
			slog.ErrorContext(r.Context(), "render", "page", p.File, "err", err)
			if !fw.wrote {
				msg := "internal server error"
				if v.opts.Reload {
					msg = err.Error() // development: show the cause
				}
				http.Error(w, msg, http.StatusInternalServerError)
			}
			return
		}
		_ = bw.Flush()
	})
}

// flushWriter flushes the ResponseWriter after every chunk.
type flushWriter struct {
	w     http.ResponseWriter
	wrote bool
}

func (f *flushWriter) Write(p []byte) (int, error) {
	f.wrote = true
	n, err := f.w.Write(p)
	if fl, ok := f.w.(http.Flusher); ok {
		fl.Flush()
	}
	return n, err
}

// reloader serves pages in development, reloading them when files change.
type reloader struct {
	mu          sync.Mutex
	views       *Views
	data        DataFunc
	fingerprint uint64
	checked     time.Time
}

func (rl *reloader) current() (*Views, error) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if time.Since(rl.checked) < 200*time.Millisecond {
		return rl.views, nil
	}
	rl.checked = time.Now()
	fp, err := fingerprint(rl.views.fsys, rl.views.opts)
	if err != nil || fp == rl.fingerprint {
		return rl.views, nil
	}
	nv, err := Load(rl.views.fsys, rl.views.opts)
	if err != nil {
		return nil, err
	}
	for _, w := range nv.Warnings {
		slog.Warn("page not servable", "warning", w)
	}
	rl.views, rl.fingerprint = nv, fp
	return nv, nil
}

func (rl *reloader) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v, err := rl.current()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	for _, p := range v.Pages {
		if params, ok := matchRoute(p.Route, r.URL.Path); ok {
			for k, val := range params {
				r.SetPathValue(k, val)
			}
			v.Handler(p, rl.data).ServeHTTP(w, r)
			return
		}
	}
	http.NotFound(w, r)
}

// matchRoute matches a page route ("/users/:id") against a request path.
func matchRoute(route, path string) (map[string]string, bool) {
	rs := strings.Split(strings.Trim(route, "/"), "/")
	ps := strings.Split(strings.Trim(path, "/"), "/")
	if len(rs) != len(ps) {
		return nil, false
	}
	params := map[string]string{}
	for i, s := range rs {
		switch {
		case strings.HasPrefix(s, ":"):
			if ps[i] == "" {
				return nil, false
			}
			params[s[1:]] = ps[i]
		case s != ps[i]:
			return nil, false
		}
	}
	return params, true
}

// fingerprint hashes the names, sizes and modification times of the files
// Load reads.
func fingerprint(fsys fs.FS, opts Options) (uint64, error) {
	h := fnv.New64a()
	walk := func(fsys fs.FS, dir string) error {
		if fsys == nil {
			return nil
		}
		err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%s|%d|%d\n", p, info.Size(), info.ModTime().UnixNano())
			return nil
		})
		if isNotExist(err) {
			return nil
		}
		return err
	}
	for _, d := range []string{opts.PagesDir, opts.LayoutsDir} {
		if err := walk(fsys, d); err != nil {
			return 0, err
		}
	}
	if err := walk(opts.CompiledTS, "."); err != nil {
		return 0, err
	}
	return h.Sum64(), nil
}
