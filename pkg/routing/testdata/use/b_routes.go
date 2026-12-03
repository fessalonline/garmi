package use

import "net/http"

//go:use Audit Timing
//go:route POST /orders
func (c *OrderController) Create(w http.ResponseWriter, r *http.Request) {}

//go:route GET /health
func (c *HealthController) Show(w http.ResponseWriter, r *http.Request) {}

type HealthController struct{}
