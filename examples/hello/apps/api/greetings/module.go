// Package greetings is the greetings bounded context.
package greetings

import "github.com/fessalonline/garmi/pkg/modkit"

// Module declares the greetings feature. Other modules may use only what
// Exports lists (enforced by `garmi lint boundaries`).
var Module = modkit.ModuleDef{
	Name:        "greetings",
	Imports:     []modkit.Module{},
	Providers:   []any{NewService},
	Controllers: []any{NewGreetingsController},
	Exports:     []any{NewService},
}
