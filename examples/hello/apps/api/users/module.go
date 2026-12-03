// Package users is the users bounded context.
package users

import "github.com/fessalonline/garmi/pkg/modkit"

// Module declares the users feature. Other modules may use only what
// Exports lists (enforced by `garmi lint boundaries`).
var Module = modkit.ModuleDef{
	Name:        "users",
	Imports:     []modkit.Module{},
	Providers:   []any{NewRepository, NewService},
	Controllers: []any{NewUsersController},
	Exports:     []any{NewService},
}
