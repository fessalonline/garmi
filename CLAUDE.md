@AGENTS.md

# CLAUDE.md

This adds Claude Code guidance to the shared `AGENTS.md`. Every command lives in `project.md` §9.
Never invent a command: if `garmi <cmd> --help` doesn't list it, it doesn't exist.

## Plan mode on Garmi
- Use plan mode for anything touching more than one package, any new command, executor or
  generator, and every change to a rule in `project.md`.
- A plan that changes architecture (the module system, DI, persistence, routing, the template
  contract or the dependency list) starts with an ADR in `docs/adr/`. Implement only after it is
  accepted.
- A plan names the files it touches, the existing helpers it reuses, and the verification
  commands it will run.

## Boundary-lint workflow
1. Put the code in its feature package: the port next to the domain types, the adapter in a
   sibling file, and the wiring in `cmd/<app>/`.
2. Change a module's surface only through `Exports`.
3. Regenerate the wiring: `garmi g wire -p <app>`.
4. Check: `garmi lint boundaries` and `garmi graph --validate` (in `examples/hello`, use
   `bin/garmi -C examples/hello …`).
5. A violation means the design is wrong. Fix the import. Never silence the analyzer.

## `garmi g` reference
| Generator | Use |
|---|---|
| `app <name> --kind=api\|web\|lib` | New project |
| `resource <name> [--web <web-app>]` | Wired CRUD feature: MVC pages in a web app, JSON in an api app |
| `module <name> [--with-repository]` | Feature module (sqlc repository and UoW service) |
| `controller\|service\|middleware\|adapter <name> -m <module>` | Pieces of a module; attach middleware with `//go:use` |
| `config <module> --key NAME:type[=default]` | Module settings, read from `Env` |
| `repository <name> --engine=sqlc\|ent\|gorm` | Repository adapter |
| `page <path> -p <app>` | `.gox` page |
| `migration <name> -p <app>` | Up/down SQL files |
| `graphql <name> -p <app>` | gqlgen schema and TypeScript client types |
| `wasm-component <name> -p <app>` | TinyGo island |
| `mobile-app <name> --web <app>` | WebView app sharing pages |
| `mobile-lib\|mobile-native\|interop-flutter <name>` | Native options |
| `migrate <src> --from=nestjs\|express\|nextjs -p <app>` | Port a TypeScript app |
| `wire -p <app>` | Explicit DI wiring, routes and OpenAPI |

Use `--dry-run` to preview a generator. Afterwards, run `go build ./...` and the boundary lint.

## Never do this
- Never resolve dependencies by reflection, struct tags or `fx` providers.
- Never put a transaction in `context.Context`, and never write a generic repository.
- Never fake a missing toolchain. Report the `Err…NotAvailable` message and stop.
- Never ship a page to mobile implicitly: list its `platforms`. Native APIs go only through an
  injected `mobile.Capabilities`.
- Never run `garmi ai sync` in this repository. In workspaces, never hand-edit files listed in
  `garmi-ai.lock`.
- Never update golden files without reviewing the diff.
- Never commit without `-s` (DCO sign-off).

## Before you finish
Run `go build ./... && go vet ./... && go test ./...` and `gofmt -l .`. If behaviour changed,
update `project.md` or `docs/` in the same change.
