---
name: garmi-controller
description: Add or change a Garmi HTTP controller with //go:route tags and generated route registration. Use when adding an endpoint, changing a route, or when routes_gen.go is out of date.
---

# Garmi controllers

Controllers are structs whose methods carry route tags:

```go
type UsersController struct{ svc *Service }

func NewUsersController(svc *Service) *UsersController { return &UsersController{svc: svc} }

//go:route GET /users/:id
func (c *UsersController) Show(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	...
}
```

## Steps

1. Scaffold: `garmi g controller <name> -p <app> -m <module>`; it adds the constructor to
   the module's `Controllers`.
2. Tag every handler method `//go:route METHOD /path/:param` (GET, POST, PUT, PATCH,
   DELETE, HEAD, OPTIONS). Read params with `r.PathValue("param")`.
3. Run `garmi g wire -p <app>`. It writes `<module>/routes_gen.go`
   (`RegisterXControllerRoutes`), `cmd/<app>/wire_gen.go` and `<app>/api/openapi.json`.
   Never edit generated files.
4. Test handlers with `httptest` through a `routing.Router`.

Duplicate routes and malformed tags are reported with file:line by `garmi g wire`.
For latency-sensitive endpoints you may register handlers explicitly with
`router.HandleFunc(method, path, fn)` instead of tags.
