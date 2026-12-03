// Package mobile is the mobile mobile app: the .gox pages of the web web app,
// rendered for iOS and Android with the mobile layout, served in-process to a
// native WebView. The same handler runs in the desktop preview (cmd/mobile).
package mobile

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"os"

	"github.com/fessalonline/garmi/pkg/gox"
	gmobile "github.com/fessalonline/garmi/pkg/mobile"
	"github.com/fessalonline/garmi/pkg/mvc"
	"github.com/fessalonline/garmi/pkg/routing"

	site "hello/apps/web"
)

// The pages, layouts (including layouts/mobile.gox), globals and page data
// are the web app's: only pages whose frontmatter lists ios or android ship.
var (
	files   fs.FS = site.Files
	globals       = site.Globals
	data          = site.Data
)

// devDir is the web app, relative to this app (desktop preview reloads).
const devDir = "../web"

// Platform is the page platform: the compile target on a device, or
// GARMI_MOBILE_PLATFORM (ios by default) in the desktop preview.
func Platform() gox.Platform {
	switch gmobile.Current() {
	case gmobile.IOS:
		return gox.PlatformIOS
	case gmobile.Android:
		return gox.PlatformAndroid
	}
	if os.Getenv("GARMI_MOBILE_PLATFORM") == "android" {
		return gox.PlatformAndroid
	}
	return gox.PlatformIOS
}

// New builds the app's handler. caps is the native bridge on devices and
// gmobile.Unavailable in the desktop preview; dev re-reads pages from disk.
func New(caps gmobile.Capabilities, dev bool) (http.Handler, error) {
	pages := files
	if dev {
		pages = os.DirFS(devDir)
	}
	views, err := mvc.Load(pages, mvc.Options{Globals: globals, Platform: Platform(), Layout: "mobile", Reload: dev})
	if err != nil {
		return nil, err
	}
	for _, w := range views.Warnings {
		slog.Warn("page not servable", "warning", w)
	}
	r := routing.New()
	if err := views.Register(r, data); err != nil {
		return nil, err
	}
	// The capabilities the device provides, for pages that adapt to them.
	err = r.Handle(http.MethodGet, "/_garmi/capabilities", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		avail := map[string]bool{}
		for _, c := range gmobile.AllCapabilities {
			avail[c] = caps.Available(c)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"platform": caps.Platform(), "capabilities": avail})
	}))
	return r, err
}
