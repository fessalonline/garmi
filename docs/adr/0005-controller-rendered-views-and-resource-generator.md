# 0005. Controller-rendered views and the `garmi g resource` generator

## Status

Accepted (2026-12-03)

## Context

A `--kind=web` app already has the pieces of MVC: feature modules with services and
repositories (the model), `//go:route` controllers, and `.gox` pages and layouts (the views).
What it lacks is the link between controller and view:

- Pages are routed by file name (`pages/users/[id].gox` → `GET /users/:id`). No controller runs
  first.
- Every page gets its variables from one app-wide function (`site.Data`), and their types from one
  app-wide declaration (`site.Globals`). A page cannot receive a typed view model such as a
  `products.Product`.
- Controllers write raw responses (JSON or text). There is no way to render a view, and no
  pattern for HTML forms: POST, validate, then redirect or re-render with errors.
- A CRUD feature needs five commands (`module`, `controller`, `page` × n, `wire`) plus hand edits,
  and the result is not an MVC flow.

Scriggo templates are type-checked when they are compiled, so every variable a view uses must be
declared with its Go type before compilation. Any design has to provide those declarations.

## Decision

### Views: a second directory, rendered only by controllers

- A web app gets a **`views/` directory** next to `pages/`. Pages stay file-routed. Views are
  never routed: only a controller can render them. They use the same layouts and `.gox` syntax.
- A feature module declares the variables its views use, with their Go types, in a
  **`mvc.ViewSet`**, usually in `<feature>/views.go`:

  ```go
  var Views = mvc.ViewSet{
  	Dir:  "products", // views/products/*.gox
  	Vars: map[string]any{"product": (*Product)(nil), "products": (*[]Product)(nil), "form": (*Form)(nil)},
  }
  ```

  A view is compiled with the app's `Globals` plus the `Vars` of its own view set, so
  `{{ product.Name }}` is checked against `products.Product`.
- `garmi g wire` collects every feature's exported `Views` into a generated `ViewSets()` function
  in `wire_gen.go`. The composition root passes it to `mvc.Load`, so a new feature needs no hand
  edits.
- `pkg/mvc` gains **`(*Views).Render(w, r, "products/show", vars)`**, plus `Redirect` and status
  helpers. It streams like page rendering does, and it follows `Options.Reload` in development.
- `*mvc.Views` is an **external** of web apps: `cmd/<app>/main.go` loads the views before calling
  `Build`, and controllers take `*mvc.Views` as a constructor parameter, which keeps constructor
  injection explicit.

### Forms and safety

- Generated forms use only `GET` and `POST`, the methods HTML forms support. Update is
  `POST /x/:id` and delete is `POST /x/:id/delete`.
- Web apps wrap the router in Go's `http.CrossOriginProtection` (standard library since Go 1.25),
  which rejects cross-origin unsafe requests. This gives CSRF protection without tokens or new
  dependencies.
- A validation error re-renders the form with `422 Unprocessable Entity`. Success redirects with
  `303 See Other` (post/redirect/get).

### Persistence in web apps

- The web app template gains the same `DB` and `Work` externals as the api template. They are
  opened only when `GARMI_DB_DRIVER` and `DATABASE_URL` are set, so web apps without a database
  still start.
- The generated `Build` fails with a clear error if a constructor needs an external that is nil,
  for example "products.NewService needs Externals.Work: set GARMI_DB_DRIVER and DATABASE_URL".
  It does not panic at request time.

### `garmi g resource <name>`

The command generates a complete, already-wired CRUD feature. It picks the shape from the target
app's kind:

| Target (`-p`) | Generates in the target | With `--web <web-app>` (api target only) |
|---|---|---|
| web app (has `pages/`) | module, sqlc repository, UoW service, HTML controller, `views/<name>/{index,show,form}.gox`, `views.go` | n/a |
| api app | module, sqlc repository, UoW service, JSON controller with full CRUD | in the web app: a typed HTTP client for the API (a port and its adapter), an HTML controller and views. The web app talks to the api; it has no database code |
| lib, mobile | refuses, naming the kinds it supports | n/a |

It then runs `garmi g wire` on every app it touched, so the result builds and serves at once.
The repository, service and controllers cover list, get, create, update and delete. The entity
starts with `ID` and `Name`, like `garmi g module --with-repository`.

## Consequences

- MVC becomes a first-class shape for web apps, with typed view models, while file-routed pages
  keep working unchanged.
- Web apps take on `pkg/mvc`, the DB externals and cross-origin protection in their template.
  Existing web apps keep working. To use `resource` in an existing web app, add the `Views`
  external (the generator stops with the exact edit if it is missing).
- Views are web-only for now: mobile apps share `pages/`, not `views/`.
- A view set's `Vars` must match what its controller passes. A mismatch shows up as a compile
  error at startup (in tests too, through the generated view test), not as a runtime surprise.
- More generated code to maintain: full-CRUD templates for the repository, sqlc queries, service,
  JSON controller, HTML controller, client and views. Golden tests cover them.
- Not in scope: custom fields (`--fields name:string,price:int`), pagination, authentication,
  and views on mobile. Each needs its own decision.
