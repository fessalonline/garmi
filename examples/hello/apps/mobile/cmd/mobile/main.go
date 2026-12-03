// Command mobile is the desktop preview of the mobile mobile app: the same
// handler the device runs, without native capabilities. `garmi mobile dev`
// runs it with live reload; GARMI_MOBILE_PLATFORM=android previews Android.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	gmobile "github.com/fessalonline/garmi/pkg/mobile"
	"github.com/fessalonline/garmi/pkg/modkit"
	"github.com/fessalonline/garmi/pkg/observe"

	app "hello/apps/mobile"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "mobile:", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observe.NewLogger(observe.Options{Level: observe.LevelFromEnv("GARMI_LOG_LEVEL", slog.LevelInfo)})
	slog.SetDefault(logger)
	caps := gmobile.Unavailable(gmobile.Desktop, "desktop preview; run on a simulator or device for native capabilities")
	h, err := app.New(caps, os.Getenv("GARMI_DEV") != "")
	if err != nil {
		return err
	}
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8090"
	}
	srv := &http.Server{Addr: addr, Handler: h}
	lc := modkit.NewLifecycle()
	_ = lc.Append(modkit.Hook{
		Name: "http",
		OnStart: func(context.Context) error {
			go func() {
				if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					logger.Error("http server", "err", err)
				}
			}()
			logger.Info("mobile preview", "addr", addr, "platform", app.Platform())
			return nil
		},
		OnStop: srv.Shutdown,
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return lc.Run(ctx)
}
