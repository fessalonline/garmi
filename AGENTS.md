# AGENTS.md — shared instructions for all AI coding agents

This file is read by Claude Code (via `@AGENTS.md` in `CLAUDE.md`), Cursor, Copilot and Codex.
The architecture source of truth is `project.md`. If this file disagrees with it, `project.md` wins.

## Project

Garmi (working name Project Algebra) is a Go-native full-stack web framework and a monorepo CLI
(`garmi`). Module path: `github.com/mfessal/garmi`. The Go version floor is the one in `go.mod`.

## Layout

```
cmd/garmi/          CLI entrypoint (calls internal/cli.Execute)
internal/cli/       Cobra commands
internal/workspace/ garmi.yaml/project.yaml, discovery, graph, affected
internal/scheduler/ task DAG, executor registry, content-addressed cache
internal/executors/ go-build, go-test, ssr-build, graphql-gen, typecheck, wasm-build,
                    dev-serve, mobile-build (+ mobile toolchain checks)
internal/generators/ `garmi g …` generators (+ wire); templates in internal/templates
internal/lint/      module boundary analyzer
internal/doctor/    toolchain checks
internal/ai/        garmi-ai.yaml manifest, sync/lock/doctor; adapters/ (claude, cursor,
                    copilot, codex); packs/ (embedded skills, agents, rules); mcp/ (MCP server)
internal/graphqlts/ GraphQL SDL → TypeScript client types
pkg/mvc/            .gox pages → routes, streaming SSR handlers, dev reload, island()
pkg/modkit/         ModuleDef, Module, Registry; fx lifecycle hooks only
pkg/routing/        Router (net/http ServeMux) and //go:route tag parser
pkg/gox/            .gox frontmatter, parser, engines (scriggo, quicktemplate, templ),
                    TS module generation and the goja runtime for `script: ts` pages
pkg/tsmap/          TypeScript 7.1 content mapper (snapshot API via Node.js)
pkg/uow/            explicit Unit of Work (session passed to repositories)
pkg/observe/        slog-based structured logging
pkg/mobile/         device Capabilities, native Host bridge, in-process WebView server;
                    ios.go / android.go / desktop.go build tags
project.md          architecture handbook
```

## Build and test

```sh
go build ./...
go vet ./...
go test ./...
go run ./cmd/garmi --help
go test ./pkg/gox -run Golden -update   # regenerate golden files, then review the diff
```

## Architecture rules (all agents must follow)

1. **DI**: constructor injection is the default and only DI mechanism for providers. No
   reflection-based dependency resolution. `go.uber.org/fx` is used only for lifecycle hooks
   (`OnStart`/`OnStop`), never for dependency resolution.
2. **Modules**: every feature is a `modkit.ModuleDef{Imports, Providers, Controllers, Exports}`.
   Other modules may use only what is listed in `Exports`.
3. **Routing**: controller methods carry `//go:route METHOD /path/:param`. Registration is
   generated or written explicitly; no reflection on the request path.
4. **Persistence**: repository interface in the domain (port), implementation in the same
   feature package (adapter). sqlc is the default engine; Ent and GORM are opt-in.
5. **Transactions**: use `pkg/uow`. Pass `uow.Session` explicitly to repository methods. Never
   store a transaction in `context.Context`; no ambient or proxy transactions.
6. **No generic `BaseRepository[T]`**. Feature-specific interfaces only; duplication across
   bounded contexts is acceptable.
7. **Hexagonal Lite**: ports and adapters live together in the feature package; the
   composition root is `cmd/<app>/`. No `domain/application/infrastructure` directory tree.
8. **Boundaries**: no feature→feature implementation imports; `pkg/platform` must not import
   any feature; `pkg/` must not import `internal/`.
9. **Plugins**: external `garmi-*` binaries over versioned JSON/stdio. Never Go's `plugin` package.
10. **External toolchains** (TinyGo, tsgo, gqlgen, Xcode, Android NDK): if unavailable, return
    a named `Err…NotAvailable`/`Err…NotInstalled` with an actionable message. Never fake output.

## Conventions

- Go: `gofmt`, `go vet` clean. Errors wrapped with `%w`; sentinel errors are exported `Err…` vars.
- Tests: table-driven, `testify/require` for preconditions and `assert` for checks. Golden
  files live in `testdata/` and are regenerated only with `-update`.
- Logging: `pkg/observe` (`log/slog`). No `fmt.Println` in library code.
- Templates and AI pack files are embedded with `//go:embed`.
- Do not add dependencies outside the approved list in `project.md` without discussion.

## Commits

One logical change per commit; run `go build ./... && go test ./...` first.
