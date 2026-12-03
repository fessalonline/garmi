// Package orders is the orders bounded context.
package orders

import "github.com/fessalonline/garmi/pkg/modkit"

// Module declares the orders feature. Other modules may use only what
// Exports lists (enforced by `garmi lint boundaries`).
var Module = modkit.ModuleDef{
	Name:        "orders",
	Imports:     []modkit.Module{},
	Providers:   []any{NewRepository, NewService},
	Controllers: []any{NewOrdersController},
	Exports:     []any{NewService},
}
