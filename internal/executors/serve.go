package executors

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fessalonline/garmi/internal/scheduler"
	"github.com/fessalonline/garmi/internal/workspace"
	"github.com/fessalonline/garmi/pkg/gox"
)

// DevServe runs a web or API app for development (`garmi run serve`):
//
//   - The Go program is built with `go build` into dist/dev/app and run with
//     GARMI_DEV=1 and ADDR set to an internal port, so the generated site
//     package reads pages from disk and mvc reloads changed .gox files
//     without a restart. A change to a .go or .sql file rebuilds it and
//     restarts it; a failed build keeps the running app.
//   - A garmi reverse proxy on the public port forwards to the app, appends
//     an HMR client to HTML responses and serves Server-Sent Events at
//     /__garmi/hmr: "reload" after a .gox page, layout, island or app
//     restart, "css" after a stylesheet change.
//   - .gox changes, and changes to .ts templates in pages/, layouts/ and
//     views/, also re-run the ssr-build executor (manifest, TypeScript
//     compilation, quicktemplate/templ code generation). An app with
//     TypeScript templates is compiled once at startup too.
//   - With TinyGo, islands/<name> are rebuilt into dist/wasm on change.
//   - Output of every process is streamed with a colored project prefix.
//
// Options: main (default ./cmd/<project>), port (default 8080), poll
// (watch interval, default 300ms).
type DevServe struct{}

// HMRPath is the Server-Sent Events endpoint of the dev proxy.
const HMRPath = "/__garmi/hmr"

// Name implements scheduler.Executor.
func (DevServe) Name() string { return "dev-serve" }

// LongRunning implements scheduler.LongRunning: output is streamed, never cached.
func (DevServe) LongRunning() bool { return true }

// Prepare implements scheduler.Executor.
func (DevServe) Prepare(_ context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	if t.Project.GoModule == "" {
		return scheduler.Invocation{}, fmt.Errorf("dev-serve: project %s has no go.mod", t.Project.Name)
	}
	port := t.Option("port", "8080")
	if _, err := strconv.Atoi(port); err != nil {
		return scheduler.Invocation{}, fmt.Errorf("dev-serve: port must be a number, got %q", port)
	}
	if _, err := LookPath("go"); err != nil {
		return scheduler.Invocation{}, fmt.Errorf("dev-serve: %w", ErrGoNotAvailable)
	}
	bin := "dist/dev/app" + exeSuffix()
	return scheduler.Invocation{Command: "go", Args: []string{"build", "-o", bin, DevServe{}.main(t), "&&", bin, "# proxy :" + port},
		Dir: t.Project.Rel}, nil
}

func (DevServe) main(t *scheduler.Task) string {
	return t.Option("main", "./cmd/"+t.Project.Name)
}

// Execute implements scheduler.Executor. It returns when ctx is cancelled.
func (d DevServe) Execute(ctx context.Context, t *scheduler.Task, inv scheduler.Invocation, out io.Writer) error {
	dir := t.Project.Dir
	sub := func(name string) io.Writer {
		if pw, ok := out.(*scheduler.PrefixWriter); ok {
			return pw.Sub(name)
		}
		return out
	}
	poll, err := time.ParseDuration(t.Option("poll", "300ms"))
	if err != nil {
		return fmt.Errorf("dev-serve: poll: %w", err)
	}
	appAddr, err := freeAddr()
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", ":"+t.Option("port", "8080"))
	if err != nil {
		return fmt.Errorf("dev-serve: %w", err)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	hub := newHMRHub()
	var wg sync.WaitGroup

	// The app: built, run, and rebuilt and restarted when Go or SQL files change.
	app := newDevApp(dir, d.main(t), []string{"GARMI_DEV=1", "ADDR=" + appAddr}, sub("app"), sub("build"))
	app.started = func(n int) {
		// Reload open pages once the new process accepts connections.
		if waitListening(ctx, appAddr, 30*time.Second) {
			if n > 1 {
				fmt.Fprintln(sub("watch"), "app restarted")
			}
			hub.send("reload")
		}
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		app.run(ctx, poll)
	}()

	// Proxy with HMR injection.
	srv := &http.Server{Handler: devProxy(appAddr, hub), ReadHeaderTimeout: 10 * time.Second}
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = srv.Serve(ln)
	}()
	fmt.Fprintf(out, "dev server on http://localhost:%d (app on %s; HMR %s)\n", ln.Addr().(*net.TCPAddr).Port, appAddr, HMRPath)

	// Watchers.
	log := sub("watch")
	wg.Add(2)
	go func() {
		defer wg.Done()
		ssrTask := &scheduler.Task{Project: t.Project, Name: "ssr", Config: workspace.TaskConfig{Executor: "ssr-build"}, WorkspaceRoot: t.WorkspaceRoot}
		ssr := func() {
			if inv, err := (SSRBuild{}).Prepare(ctx, ssrTask); err != nil {
				fmt.Fprintf(log, "ssr: %v\n", err)
			} else if err := (SSRBuild{}).Execute(ctx, ssrTask, inv, sub("ssr")); err != nil {
				fmt.Fprintf(log, "ssr: %v\n", err)
			}
		}
		if hasTypeScript(dir) {
			// TypeScript pages and templates render from compiled JavaScript:
			// compile once now, so they work from the first request.
			ssr()
			hub.send("reload")
		}
		pollChanges(ctx, dir, []string{"pages/**/*.gox", "layouts/**/*.gox", "pages/**/*.ts", "layouts/**/*.ts", "views/**/*.ts", "!**/*.d.ts", "!**/*.gen.ts"}, poll, func(changed []string) {
			fmt.Fprintf(log, "changed %s\n", strings.Join(changed, ", "))
			ssr()
			hub.send("reload")
		})
	}()
	go func() {
		defer wg.Done()
		pollChanges(ctx, dir, []string{"**/*.css", "!dist/**", "!node_modules/**"}, poll, func(changed []string) {
			fmt.Fprintf(log, "changed %s\n", strings.Join(changed, ", "))
			hub.send("css")
		})
	}()
	if names, _ := Islands(dir); len(names) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			build := func() {
				if err := BuildIslands(ctx, dir, names, "z", sub("wasm")); err != nil {
					fmt.Fprintf(log, "islands: %v\n", err)
					return
				}
				hub.send("reload")
			}
			build()
			pollChanges(ctx, dir, []string{IslandsDir + "/**"}, poll, func([]string) { build() })
		}()
	}

	<-ctx.Done()
	shutdown, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	hub.close()
	_ = srv.Shutdown(shutdown)
	wg.Wait()
	return nil
}

func freeAddr() (string, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	defer l.Close()
	return l.Addr().String(), nil
}

// waitListening reports whether addr accepts a connection within limit.
func waitListening(ctx context.Context, addr string, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			_ = c.Close()
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
	return false
}

// pollChanges calls fn with the paths (project-relative) that were added,
// removed or modified, checking every interval.
func pollChanges(ctx context.Context, dir string, patterns []string, every time.Duration, fn func([]string)) {
	snap := func() map[string]time.Time {
		files, _ := workspace.Glob(dir, patterns)
		m := map[string]time.Time{}
		for _, f := range files {
			if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
				m[f] = info.ModTime()
			}
		}
		return m
	}
	last := snap()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		cur := snap()
		var changed []string
		for f, m := range cur {
			if old, ok := last[f]; !ok || !old.Equal(m) {
				changed = append(changed, f)
			}
		}
		for f := range last {
			if _, ok := cur[f]; !ok {
				changed = append(changed, f)
			}
		}
		last = cur
		if len(changed) > 0 {
			fn(changed)
		}
	}
}

// --- HMR ------------------------------------------------------------------------

type hmrHub struct {
	mu     sync.Mutex
	subs   map[chan string]struct{}
	closed bool
}

func newHMRHub() *hmrHub { return &hmrHub{subs: map[chan string]struct{}{}} }

func (h *hmrHub) subscribe() (chan string, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := make(chan string, 8)
	if h.closed {
		close(ch)
		return ch, func() {}
	}
	h.subs[ch] = struct{}{}
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
	}
}

func (h *hmrHub) send(event string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- event:
		default: // slow client: drop; it reloads on the next event anyway
		}
	}
}

func (h *hmrHub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for ch := range h.subs {
		delete(h.subs, ch)
		close(ch)
	}
}

func (h *hmrHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ch, done := h.subscribe()
	defer done()
	fmt.Fprint(w, "retry: 500\n: connected\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			fmt.Fprintf(w, "event: %s\ndata: {}\n\n", ev)
			fl.Flush()
		}
	}
}

// HMRClient is appended to HTML responses by the dev proxy. The first
// "reload" after connecting is ignored (it reports the app that served the
// page); a reconnect after the dev server restarts reloads the page.
const HMRClient = `<script>/* garmi dev HMR */(()=>{let ready=false;const es=new EventSource("` + HMRPath + `");` +
	`es.addEventListener("reload",()=>{if(ready)location.reload();ready=true;});` +
	`es.addEventListener("css",()=>{for(const l of document.querySelectorAll('link[rel="stylesheet"]')){const u=new URL(l.href);u.searchParams.set("garmi",Date.now());l.href=u.href;}});})();</script>`

const restartingPage = `<!doctype html><title>garmi dev</title><p style="font-family:sans-serif">The app is (re)starting; ` +
	`this page reloads when it is up. Build errors are shown in the terminal.</p>` + HMRClient

func devProxy(appAddr string, hub *hmrHub) http.Handler {
	target := &url.URL{Scheme: "http", Host: appAddr}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
			pr.Out.Header.Del("Accept-Encoding") // keep HTML uncompressed so the client can be appended
		},
		FlushInterval: -1, // keep SSR streaming
		ModifyResponse: func(res *http.Response) error {
			if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") || res.Request.Method == http.MethodHead {
				return nil
			}
			res.Header.Del("Content-Length")
			res.ContentLength = -1
			res.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(res.Body, strings.NewReader(HMRClient)), res.Body}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, context.Canceled) {
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, restartingPage)
		},
	}
	mux := http.NewServeMux()
	mux.Handle(HMRPath, hub)
	mux.Handle("/", rp)
	return mux
}

// hasTypeScript reports whether the web app at dir has .ts templates or
// `script: ts` pages.
func hasTypeScript(dir string) bool {
	if ts, err := tsTemplates(dir, "pages", "layouts", "views"); err == nil && len(ts) > 0 {
		return true
	}
	pages, err := workspace.Glob(dir, []string{"pages/**/*.gox"})
	if err != nil {
		return false
	}
	for _, f := range pages {
		src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			continue
		}
		if d, err := gox.Parse(f, src); err == nil && d.Frontmatter.Script == gox.ScriptTS {
			return true
		}
	}
	return false
}
