This is a Garmi workspace (Go-native full-stack framework and `garmi` monorepo CLI).

- Features are `modkit.ModuleDef{Imports, Providers, Controllers, Exports}`; use only a
  module's `Exports`. Constructor injection only; lifecycle hooks are `modkit.Hook{OnStart, OnStop}`.
- Persistence: repository port next to domain types, adapter in a sibling file (sqlc by
  default); transactions via `uow.UnitOfWork` with `uow.Session` passed explicitly; no
  ambient transactions, no `BaseRepository[T]`, no domain/application/infrastructure trees.
- Controllers use `//go:route METHOD /path/:param`; regenerate wiring with `garmi g wire`.
- Prefer generators (`garmi g …`, `--dry-run` first) over hand-written boilerplate; never
  edit generated files (`wire_gen.go`, `routes_gen.go`, files managed by `garmi ai sync`).
- Missing toolchains (TinyGo, TypeScript 7.1, gqlgen) must fail with their named error.
- Before finishing: `go build ./... && garmi lint boundaries && garmi graph --validate &&
  garmi run test`.
