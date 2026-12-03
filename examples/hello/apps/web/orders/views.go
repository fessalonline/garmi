package orders

import "github.com/fessalonline/garmi/pkg/mvc"

// Form is the view model of views/orders/form.gox: the submitted values
// and the validation errors, keyed by field.
type Form struct {
	ID     int64 // 0 for a new order
	Name   string
	Errors map[string]string
}

// Views declares the variables of views/orders/*.gox and their types, so
// the templates are type-checked against them at startup. `garmi g wire`
// collects it into the app's ViewSets().
var Views = mvc.ViewSet{
	Dir: "orders",
	Vars: map[string]any{
		"order":  (*Order)(nil),
		"orders": (*[]Order)(nil),
		"form":   (*Form)(nil),
	},
}
