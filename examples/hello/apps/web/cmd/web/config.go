package main

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/fessalonline/garmi/pkg/config"
	"github.com/fessalonline/garmi/pkg/observe"
)

// appConfig holds the composition root's own settings. Feature modules read
// theirs through a NewConfig provider (`garmi g config <module>`), from the
// Env external.
type appConfig struct {
	Addr        string        // ADDR, default :8080
	LogLevel    slog.Level    // GARMI_LOG_LEVEL: debug, info (default), warn or error
	DBDriver    string        // GARMI_DB_DRIVER, e.g. pgx
	DatabaseURL config.Secret // DATABASE_URL
}

// loadAppConfig reads appConfig from src and reports every invalid value.
func loadAppConfig(src config.Source) (appConfig, error) {
	r := config.NewReader(src, "")
	c := appConfig{
		Addr:        r.String("ADDR", ":8080"),
		DBDriver:    r.String("GARMI_DB_DRIVER", ""),
		DatabaseURL: r.Secret("DATABASE_URL", ""),
	}
	level, err := observe.ParseLevel(r.String("GARMI_LOG_LEVEL", "info"))
	if err != nil {
		return c, errors.Join(r.Err(), fmt.Errorf("GARMI_LOG_LEVEL: %w", err))
	}
	c.LogLevel = level
	return c, r.Err()
}
