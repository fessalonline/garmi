// Command api is the composition root of the api application.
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
	"github.com/fessalonline/garmi/pkg/observe"
	"github.com/fessalonline/garmi/pkg/routing"
	"github.com/fessalonline/garmi/pkg/uow"
)

// Externals are the values the composition root supplies to the generated
// wiring (wire_gen.go). `garmi g wire` matches constructor parameters to
// these fields by type; add a field here to make a new platform value
// injectable.
type Externals struct {
	DB     uow.DBTX
	Work   uow.UnitOfWork
	Logger *slog.Logger
	// Env is where modules read their settings (their NewConfig providers):
	// the process environment, then a .env file in the working directory.
	Env config.Source
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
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
	db, err := openDB(cfg)
	if err != nil {
		return err
	}
	container, err := Build(Externals{DB: db, Work: uow.New(db), Logger: logger, Env: env})
	if err != nil {
		return err
	}
	router := routing.New()
	if err := container.RegisterRoutes(router); err != nil {
		return err
	}

	addr := cfg.Addr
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
			logger.Info("listening", "addr", addr)
			return nil
		},
		OnStop: srv.Shutdown,
	}, modkit.Hook{Name: "db", OnStop: func(context.Context) error { return db.Close() }})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return lc.Run(ctx)
}

// openDB opens the database named by GARMI_DB_DRIVER and DATABASE_URL. The
// driver package must be imported (e.g. in a drivers.go file in this
// directory: import _ "github.com/jackc/pgx/v5/stdlib").
func openDB(cfg appConfig) (*sql.DB, error) {
	if cfg.DBDriver == "" || cfg.DatabaseURL.IsZero() {
		return nil, errors.New("set GARMI_DB_DRIVER and DATABASE_URL (and import the driver package) to start the server")
	}
	return sql.Open(cfg.DBDriver, cfg.DatabaseURL.Reveal())
}
