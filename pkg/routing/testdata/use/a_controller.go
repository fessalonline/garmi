package use

import "net/http"

// OrderController's routes all run behind the guard and the rate limit.
//
//go:use Guard
//go:use auth.RateLimit
type OrderController struct{}

//go:route GET /orders
func (c *OrderController) List(w http.ResponseWriter, r *http.Request) {}
