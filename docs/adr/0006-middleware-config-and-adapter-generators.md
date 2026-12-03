# 0006. Middleware, configuration and adapter generators

## Status

Accepted (2026-12-03)

## Context

Garmi ports a NestJS-style CLI to Go. A review of NestJS generators (guard, interceptor, filter,
pipe, decorator, provider, environments and others) found that most of them either already
exist in Garmi under another name or contradict `project.md`: Go has no decorators or classes,
and struct tags and reflection are banned. Three gaps remain:

- **Middleware.** `pkg/routing` defines `Middleware func(http.Handler) http.Handler`, with
  `Router.Use` and `Router.Group`, but nothing generates middleware, and there is no way to
  attach middleware to one controller or route without editing the composition root by hand.
  A NestJS guard, interceptor or exception filter is middleware in Go, so all three
  requests have the same answer.
- **Configuration.** Settings are read with `os.Getenv` wherever they are needed: `ADDR`,
  `GARMI_LOG_LEVEL`, `GARMI_DB_DRIVER` and `DATABASE_URL` in `cmd/<app>/main.go`, and
  `<API>_URL` in the client that `garmi g resource --web` generates. Nothing checks a missing
  or malformed value at startup, a feature cannot be tested with other settings without
  changing process environment, and nothing keeps secrets out of logs.
- **Adapters that are not repositories.** Hexagonal Lite (§8.3) puts a port and its adapter in
  the same feature package. `garmi g repository` scaffolds that pair for persistence only. A
  mailer, a payment provider or another service's API has no generator, so every one is
  written from scratch, as `client.go.tmpl` in `garmi g resource` was.

Any design has to keep constructor injection explicit (§4): `garmi g wire` identifies a
provider by its constructor's first result type and resolves parameters by exact type.

## Decision

### `garmi g middleware <name> -p <app> -m <module> [--template=basic|guard|recover]`

- Middleware is a **provider whose type has a `Wrap` method**, not a bare function, so that
  each middleware has its own provider identity for `garmi g wire`:

  ```go
  // auth/guard.go
  type Guard struct{ policy Policy }

  func NewGuard(p Policy) *Guard { return &Guard{policy: p} }

  // Wrap implements routing.Middleware.
  func (g *Guard) Wrap(next http.Handler) http.Handler { ... }
  ```

  The method value `g.Wrap` has type `func(http.Handler) http.Handler`, so it can be assigned
  to `routing.Middleware` with no conversion and no change to `pkg/routing`.
- Middleware lives in a feature module (`-m` is required) and is added to its `Providers`.
  Middleware used by another module must be listed in `Exports`, and `garmi lint boundaries`
  enforces this like any other symbol.
- Templates:

  | Template | Replaces in NestJS | Generates |
  |---|---|---|
  | `basic` (default) | interceptor | before and after hooks around `next` |
  | `guard` | guard | a `Policy` port (`Allow(r *http.Request) error`) and a deny-all adapter, so the generated code is safe until replaced. `ErrUnauthenticated` answers 401 and `ErrForbidden` answers 403 in api apps. In web apps both redirect to a login path with 303 |
  | `recover` | exception filter | recovers panics, logs them with `slog`, and answers 500: a JSON error body in api apps, a plain error page in web apps |

- **Attaching middleware.**
  - App-wide: the hand-written composition root calls `router.Use(c.Guard.Wrap)`. The
    generator prints this line. It does not edit `main.go`.
  - One controller or one route: a **`//go:use <Type>` directive** on the controller type or on
    a method that has a `//go:route` tag. `<Type>` names a provider type: `Guard` for the
    module's own, `auth.Guard` for another module's export. `garmi g wire` resolves it like a
    constructor parameter (own providers, then exports of imported modules, then
    `Externals`). A name it cannot resolve is a generation error that names the file and line.
    When an entry resolves to an external, the generated `Container` keeps the `Externals` it
    was built from in an unexported field, so `RegisterRoutes` can reach it.
  - The generated `Register<Controller>Routes` wraps routes with `r.Group("", …)`. Order is
    app-wide, then controller, then method, each in the order written.
- Kinds: api, web and lib modules. Mobile apps are refused, because their pages go through
  `mobile.Capabilities`, not HTTP middleware.

### `garmi g config <module> -p <app> [--key NAME:type[=default]]...`

- A new package, **`pkg/config`**, built on the standard library only:
  - `type Source interface{ Lookup(key string) (string, bool) }`, with `config.OS()`,
    `config.Map(map[string]string)` for tests, `config.DotEnv(path)` (a missing file is
    empty, not an error), and `config.Layered(srcs...)`, where earlier sources win.
  - A `Reader` that collects errors: `r := config.NewReader(src, "PAYMENTS")`, then
    `r.String`, `r.Int`, `r.Bool`, `r.Duration`, `r.URL` and `r.Secret`, each with a default
    or `Required`, and `r.Err()`, which reports **every** missing or invalid key at once.
  - `type Secret string`, whose `String` and `LogValue` methods print `***`, so a config
    struct can be logged safely.
- The generator writes `<module>/config.go`: a `Config` struct and
  `func NewConfig(src config.Source) (Config, error)`, added to `Providers`. Keys get the
  module's name as an upper-case prefix (`--key BASE_URL:url` in `payments` reads
  `PAYMENTS_BASE_URL`). A key with no `=default` is required. Types are `string`, `int`,
  `bool`, `duration`, `url` and `secret`. It also writes a table-driven test that uses
  `config.Map`, and adds the keys to `<app>/.env.example`.
- Any constructor in the module takes `Config` as a parameter. `garmi g wire` builds it from
  the external `Env config.Source`, so a bad value makes `Build` fail at startup with the full
  list of problems. No struct tags, no reflection, no hand edits to `main.go`.
- Templates: api and web apps gain the external `Env config.Source`, set to
  `config.Layered(config.OS(), config.DotEnv(".env"))`. Process environment wins over `.env`.
  Their app-level settings (`ADDR`, `GARMI_LOG_LEVEL`, the database variables) move to an
  unprefixed `Config` in `cmd/<app>/config.go`. The workspace `.gitignore` keeps ignoring
  `.env` and `.env.*`, with an exception for `.env.example`.
- Kinds: api, web and lib modules. Mobile is out of scope: a device has no process
  environment, so its settings need their own decision.

### `garmi g adapter <name> -p <app> -m <module> --port <Interface> [--http]`

- Generates the adapter half of a port and adapter pair for anything that is not
  persistence. Persistence keeps using `garmi g repository`.
- If `--port` names an interface in the module, the generator reads its method set with
  `go/parser` and writes one method per port method. Each one returns an error naming the
  adapter and method ("smtp.Send: not implemented"), so a stub fails loudly and never fakes a
  result. The error wraps `errors.ErrUnsupported`
  (`fmt.Errorf("smtp.Send: %w", errors.ErrUnsupported)`); a method with no error result panics
  with the same message. If the interface does not exist, the generator adds it to the module's `domain.go`
  with one example method.
- `<module>/<name>.go` holds the struct, a constructor **that returns the port type** (as the
  `NewClient` in `garmi g resource` returns `Store`, so wire binds the port to this
  adapter), and the assertion `var _ Port = (*Adapter)(nil)`. A table-driven test beside it
  calls every method and checks the stub error. Generated tests use only the standard `testing`
  package, since applications do not depend on testify.
- `--http` adds an `*http.Client` and a JSON `do` helper, as in the resource client, and takes
  its base URL and timeout from the module's `Config`. The keys are named after the adapter,
  so that two HTTP adapters in one module do not collide: adapter `stripe` in module `payments`
  adds `STRIPE_BASE_URL` and `STRIPE_TIMEOUT`, read from `PAYMENTS_STRIPE_BASE_URL` and
  `PAYMENTS_STRIPE_TIMEOUT`. The test uses `httptest.Server`.
- One port has one provider per module. If another constructor in `Providers` already returns
  the port type, the generator stops and names it. `--replace` swaps the entry in `Providers`
  and leaves the old adapter's file in place, so switching adapters is a one-line diff.
- Kinds: api, web and lib modules. Mobile is refused, because native APIs go only through an
  injected `mobile.Capabilities` (§13).

### All three

They support `--dry-run` and `--force`, detect conflicts like the other generators, and run
`garmi g wire` on the app when they finish, so the result builds at once.

## Consequences

- Guards, interceptors and exception filters each have one Go answer, and one generator
  covers all three. Route-level middleware is declared next to the route and checked by
  `garmi g wire` and `garmi lint boundaries`, not by a runtime container.
- `//go:use` is a second directive that `garmi g wire` reads, next to `//go:route`. It must be
  documented in §4 and §9 of `project.md`, and covered by golden tests.
- Settings are checked once at startup, reported together, testable without touching process
  environment, and kept out of logs when they are secrets. `pkg/config` is a new runtime
  package to maintain, though it adds no dependency.
- Generated code changes: the api and web `main` templates gain `Env` and an app `Config`, and
  the resource client reads `<API>_URL` through `config` instead of `os.Getenv`. Existing apps
  keep working. `garmi g config` and `garmi g adapter --http` stop and print the edit to
  make if the app has no `Env` external.
- Adapter stubs return errors until someone fills them in. This is deliberate, but a
  forgotten stub only fails when it is called, so the generated test covers every method.
- Not in scope: middleware and config for mobile apps; WebSocket gateways, which need a
  dependency that is not on the approved list; validation pipes, which stay explicit in the
  controller; and a lint rule that bans `os.Getenv` in feature packages. Each needs its own
  decision.
