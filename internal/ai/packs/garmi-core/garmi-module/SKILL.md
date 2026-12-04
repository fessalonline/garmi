---
name: garmi-module
description: Create or change a Garmi feature module (modkit.ModuleDef with Imports, Providers, Controllers, Exports). Use when adding a feature, wiring constructors, exposing a service to another module, or fixing a `garmi lint boundaries` error.
---

# Garmi feature modules

A feature is one Go package with a `module.go` that declares a `modkit.ModuleDef`:

```go
var Module = modkit.ModuleDef{
	Name:        "users",
	Imports:     []modkit.Module{orders.Module}, // modules whose Exports this one uses
	Providers:   []any{NewRepository, NewService},  // constructors
	Controllers: []any{NewUsersController},
	Exports:     []any{NewService},                 // the only public surface
}
```

## Steps

1. Scaffold: `garmi g module <name> -p <app>` (add `--with-repository` for a sqlc
   repository and a UnitOfWork-aware service). Preview with `--dry-run`.
2. Put domain types and the repository interface (the port) in the package; the adapter
   goes in a sibling file (`repository_sqlc.go`). No `domain/`, `application/`,
   `infrastructure/` directories.
3. Write constructors that take their dependencies as parameters:
   `func NewService(repo Repository, work uow.UnitOfWork) *Service`.
4. List constructors in `Providers`; list what other modules may use in `Exports`.
5. In the importing module, add `x.Module` to `Imports`; use only exported symbols.
6. Regenerate wiring: `garmi g wire -p <app>`. Values the app supplies (DB, logger) are
   fields of `type Externals struct` in `cmd/<app>/main.go`.
7. Verify: `go build ./... && garmi lint boundaries && garmi graph --validate`.

## Never

- No reflection or runtime container; lifecycle hooks are `modkit.Hook{OnStart, OnStop}`.
- Never import another feature's sub-packages (e.g. `users/sqlcdb`); go through its exports.
- No generic `BaseRepository[T]`.
