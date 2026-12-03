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

// Index handles GET /greetings.
//
//go:route GET /greetings
func (c *GreetingsController) Index(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintln(w, c.svc.Hello())
}
