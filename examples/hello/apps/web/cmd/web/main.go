// Command web serves the .gox pages of the web application.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/fessalonline/garmi/pkg/config"
	"github.com/fessalonline/garmi/pkg/modkit"
	"github.com/fessalonline/garmi/pkg/mvc"
	"github.com/fessalonline/garmi/pkg/observe"
	"github.com/fessalonline/garmi/pkg/routing"
	"github.com/fessalonline/garmi/pkg/uow"

	site "hello/apps/web"
)

// Externals are the values the composition root supplies to the generated
// wiring (wire_gen.go); `garmi g wire` matches constructor parameters to
// these fields by type. DB and Work stay nil unless a database is
// configured; Build reports a nil external that a constructor needs.
type Externals struct {
	Logger *slog.Logger
	Views  *mvc.Views
	DB     uow.DBTX
	Work   uow.UnitOfWork
	// Env is where modules read their settings (their NewConfig providers):
	// the process environment, then a .env file in the working directory.
	Env config.Source
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "web:", err)
		os.Exit(1)
	}
}

func run() error {
	dotenv, err := config.DotEnv(".env")
	if err != nil {
		return err
	}
	env := config.Layered(config.OS(), dotenv)
	cfg, err := loadAppConfig(env)
	if err != nil {
		return err
	}
	logger := observe.NewLogger(observe.Options{Level: cfg.LogLevel})
	// Pages are file-routed; views are rendered by controllers with the
	// variables their feature's ViewSet declares.
	views, err := mvc.Load(site.FS(), mvc.Options{
		Globals:    site.Globals,
		ViewSets:   ViewSets(),
		ViewData:   site.Data,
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
	db, err := openDB(cfg)
	if err != nil {
		return err
	}
	ext := Externals{Logger: logger, Views: views, Env: env}
	if db != nil {
		ext.DB, ext.Work = db, uow.New(db)
	}
	container, err := Build(ext)
	if err != nil {
		return err
	}
	router := routing.New()
	if err := container.RegisterRoutes(router); err != nil {
		return err
	}
	if err := views.Register(router, site.Data); err != nil {
		return err
	}

	addr := cfg.Addr
	// CrossOriginProtection rejects cross-origin POST, PUT and DELETE
	// requests (CSRF) using the browser's Sec-Fetch-Site and Origin headers.
	srv := &http.Server{Addr: addr, Handler: http.NewCrossOriginProtection().Handler(router)}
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
	}, modkit.Hook{Name: "db", OnStop: func(context.Context) error {
		if db == nil {
			return nil
		}
		return db.Close()
	}})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return lc.Run(ctx)
}

// openDB opens the database named by GARMI_DB_DRIVER and DATABASE_URL, or
// returns nil when they are unset: a web app without data features needs no
// database. The driver package must be imported (e.g. in a drivers.go file
// in this directory: import _ "github.com/jackc/pgx/v5/stdlib").
func openDB(cfg appConfig) (*sql.DB, error) {
	driver, dsn := cfg.DBDriver, cfg.DatabaseURL.Reveal()
	if driver == "" && dsn == "" {
		return nil, nil
	}
	if driver == "" || dsn == "" {
		return nil, errors.New("set both GARMI_DB_DRIVER and DATABASE_URL, or neither")
	}
	return sql.Open(driver, dsn)
}
