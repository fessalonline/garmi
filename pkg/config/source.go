// Package config reads typed settings from layered sources without struct
// tags or reflection.
//
// A feature declares a Config struct and a constructor that fills it with a
// Reader:
//
//	func NewConfig(src config.Source) (Config, error) {
//		r := config.NewReader(src, "PAYMENTS").Require("API_KEY")
//		c := Config{
//			BaseURL: r.URL("BASE_URL", "http://localhost:8081"),
//			APIKey:  r.Secret("API_KEY", ""),
//		}
//		return c, r.Err()
//	}
//
// `garmi g wire` builds it from the app's `Env config.Source` external, so a
// missing or malformed value stops the app at startup with every problem
// listed at once. Secret values print as "***" in fmt and log/slog output.
package config

import "os"

// Source looks up raw setting values by their full key, e.g. "PAYMENTS_API_KEY".
type Source interface {
	Lookup(key string) (string, bool)
}

type osSource struct{}

func (osSource) Lookup(key string) (string, bool) { return os.LookupEnv(key) }

// OS returns the process environment as a Source.
func OS() Source { return osSource{} }

// Map is an in-memory Source, typically used in tests.
type Map map[string]string

// Lookup implements Source.
func (m Map) Lookup(key string) (string, bool) {
	v, ok := m[key]
	return v, ok
}

type layered []Source

func (l layered) Lookup(key string) (string, bool) {
	for _, s := range l {
		if s == nil {
			continue
		}
		if v, ok := s.Lookup(key); ok {
			return v, true
		}
	}
	return "", false
}

// Layered returns a Source that asks each source in order; the first source
// that has a key wins. Nil sources are skipped.
func Layered(srcs ...Source) Source { return layered(srcs) }
