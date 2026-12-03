---
name: garmi-routing
description: Understand and change Garmi routing (file-system page routes, //go:route controller tags, routing.Router groups and middleware, path params). Use when a URL does not reach the expected handler or page.
---

# Routing

- Pages: `pages/index.gox` → `/`, `pages/users/index.gox` → `/users`,
  `pages/users/[id].gox` → `/users/:id`. Two pages mapping to one route is an error.
- Controllers: `//go:route GET /users/:id` on methods; `garmi g wire` generates the
  registration. Params: `r.PathValue("id")`.
- `routing.Router` wraps Go's `http.ServeMux`: `Use(mw)`, `Group(prefix, mw...)`,
  `Handle(method, path, h)`, `Routes()` for introspection. Conflicts are returned as errors.
- List routes: read `<app>/api/openapi.json` or call `router.Routes()`.
