// Command web serves the .gox pages of the web application.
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

	"github.com/fessalonline/garmi/pkg/modkit"
	"github.com/fessalonline/garmi/pkg/mvc"
	"github.com/fessalonline/garmi/pkg/observe"
	"github.com/fessalonline/garmi/pkg/routing"

	site "hello/apps/web"
)

// Externals are the values the composition root supplies to the generated
// wiring (wire_gen.go); `garmi g wire` matches constructor parameters to
// these fields by type.
type Externals struct {
	Logger *slog.Logger
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "web:", err)
		os.Exit(1)
	}
}

func run() error {
	logger := observe.NewLogger(observe.Options{Level: observe.LevelFromEnv("GARMI_LOG_LEVEL", slog.LevelInfo)})
	container, err := Build(Externals{Logger: logger})
	if err != nil {
		return err
	}
	router := routing.New()
	if err := container.RegisterRoutes(router); err != nil {
		return err
	}
	views, err := mvc.Load(site.FS(), mvc.Options{
		Globals:    site.Globals,
		CompiledTS: site.CompiledTS(),
		Islands:    site.Islands(),
		Reload:     site.Dev(),
	})
	if err != nil {
		return err
	}
	for _, w := range views.Warnings {
		logger.Warn("page not servable", "warning", w)
	}
	if err := views.Register(router, site.Data); err != nil {
		return err
	}

	addr := envOr("ADDR", ":8080")
	srv := &http.Server{Addr: addr, Handler: router}
	lc := modkit.NewLifecycle()
	_ = lc.Append(modkit.Hook{
		Name: "http",
		OnStart: func(context.Context) error {
			go func() {
				if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					logger.Error("http server", "err", err)
				}
			}()
			logger.Info("listening", "addr", addr, "pages", len(views.Pages))
			return nil
		},
		OnStop: srv.Shutdown,
	})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return lc.Run(ctx)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
