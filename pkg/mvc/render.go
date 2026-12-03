package mvc

import (
	"bufio"
	"log/slog"
	"net/http"

	"github.com/mfessal/garmi/pkg/routing"
)

// DataFunc supplies template variables for a request to a page. Returning an
// error renders a 500.
type DataFunc func(r *http.Request, p *Page) (map[string]any, error)

// Register adds a GET route for every page. Responses are streamed: the
// writer is flushed as the template renders, so large pages are sent with
// Transfer-Encoding: chunked.
func (v *Views) Register(r *routing.Router, data DataFunc) error {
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
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		bw := bufio.NewWriterSize(flushWriter{w}, 4096)
		if err := p.Template.Render(r.Context(), bw, vars); err != nil {
			slog.ErrorContext(r.Context(), "render", "page", p.File, "err", err)
			return
		}
		_ = bw.Flush()
	})
}

// flushWriter flushes the ResponseWriter after every chunk.
type flushWriter struct{ w http.ResponseWriter }

func (f flushWriter) Write(p []byte) (int, error) {
	n, err := f.w.Write(p)
	if fl, ok := f.w.(http.Flusher); ok {
		fl.Flush()
	}
	return n, err
}
