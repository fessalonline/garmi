// Package web holds the pages, views and layouts of the web application.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"os"

	"github.com/fessalonline/garmi/pkg/mvc"

	"hello/libs/shared"
)

// Files contains pages/, views/ and layouts/.
//
//go:embed pages layouts all:views
var Files embed.FS

// Dev reports whether the app runs under `garmi run serve` (GARMI_DEV set).
func Dev() bool { return os.Getenv("GARMI_DEV") != "" }

// FS returns pages, views and layouts: read from disk in development, so
// edits are served without a restart, and embedded otherwise.
func FS() fs.FS {
	if Dev() {
		return os.DirFS(".")
	}
	return Files
}

// CompiledTS is the JavaScript `garmi run ssr` compiles from `script: ts`
// pages (dist/ssr/ts, relative to the working directory; ship it next to
// the binary). Pages without it are reported in Views.Warnings.
func CompiledTS() fs.FS { return os.DirFS(envOr("GARMI_SSR_TS_DIR", "dist/ssr/ts")) }

// Islands are the WASM islands `garmi run wasm` builds (dist/wasm), served
// at /_garmi/islands/.
func Islands() fs.FS { return os.DirFS(envOr("GARMI_WASM_DIR", "dist/wasm")) }

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// Globals declares the variables every page may use; values come from Data.
var Globals = map[string]any{
	"title":   (*string)(nil),
	"path":    (*string)(nil),
	"tagline": (*string)(nil),
}

// Data supplies page variables for a request.
func Data(r *http.Request, p *mvc.Page) (map[string]any, error) {
	return map[string]any{"title": "Hello", "path": r.URL.Path, "tagline": shared.Tagline()}, nil
}
