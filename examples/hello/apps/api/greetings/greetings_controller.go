package greetings

import (
	"fmt"
	"net/http"
)

// GreetingsController serves /greetings. Routes are declared with
// //go:route and registered by the generated RegisterGreetingsControllerRoutes.
type GreetingsController struct {
	svc *Service
}

// NewGreetingsController constructs the controller.
func NewGreetingsController(svc *Service) *GreetingsController {
	return &GreetingsController{svc: svc}
}

// Index handles GET /greetings.
//
//go:route GET /greetings
func (c *GreetingsController) Index(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintln(w, c.svc.Hello())
}
