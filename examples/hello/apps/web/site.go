// Package web holds the pages and layouts of the web application.
package web

import (
	"embed"
	"net/http"

	"github.com/mfessal/garmi/pkg/mvc"
)

// Files contains pages/ and layouts/.
//
//go:embed pages layouts
var Files embed.FS

// Globals declares the variables every page may use; values come from Data.
var Globals = map[string]any{
	"title": (*string)(nil),
	"path":  (*string)(nil),
}

// Data supplies page variables for a request.
func Data(r *http.Request, p *mvc.Page) (map[string]any, error) {
	return map[string]any{"title": "Web", "path": r.URL.Path}, nil
}
