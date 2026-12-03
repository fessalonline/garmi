// Package mobile is the entry point the native shells call. `garmi mobile
// build` compiles it with `gomobile bind` into dist/mobile/android/garmi.aar
// (Java package `mobile`) and dist/mobile/ios/Garmi.xcframework (Objective-C
// prefix `Mobile`). Keep its exported API to gomobile-supported types.
package mobile

import (
	"crypto/rand"
	"encoding/hex"
	"sync"

	gmobile "github.com/fessalonline/garmi/pkg/mobile"

	app "hello/apps/mobile"
)

// Host is implemented by the shell (GarmiHost.kt / GarmiHost.swift): Call
// performs a native capability and returns JSON; Supported lists the
// capabilities it implements, comma-separated.
type Host interface {
	Call(capability, method, payload string) (string, error)
	Supported() string
}

var (
	mu  sync.Mutex
	srv *gmobile.Server
)

// Start serves the app in-process and returns the URL the WebView loads.
func Start(host Host) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	if srv != nil {
		return srv.URL, nil
	}
	h, err := app.New(gmobile.NewBridge(host), false)
	if err != nil {
		return "", err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	s, err := gmobile.Serve(h, hex.EncodeToString(b))
	if err != nil {
		return "", err
	}
	srv = s
	return s.URL, nil
}

// Stop stops the in-process server (call when the app terminates).
func Stop() {
	mu.Lock()
	defer mu.Unlock()
	if srv != nil {
		_ = srv.Close()
		srv = nil
	}
}
