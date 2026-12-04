---
name: garmi-generator
description: Use Garmi code generators (garmi g app|resource|module|controller|service|middleware|config|adapter|page|repository|migration|wire|graphql|wasm-component) safely with dry runs and conflict detection. Use before hand-writing boilerplate in a Garmi workspace.
---

# Garmi generators

| Need | Command |
|---|---|
| Workspace | `garmi new <dir> [--ai=claude,cursor,copilot,codex]` |
| App or library | `garmi g app <name> [--kind api\|web\|lib] [--ts]`; `--ts` (web) writes `.ts` layout and index page |
| Wired CRUD feature | `garmi g resource <name> -p <app> [--web <web-app>]`: MVC pages in a web app, a JSON API in an api app; `--web` adds pages in a web app that call the api; `--ts` writes `.ts` views. It runs `garmi g wire` itself |
| Feature module | `garmi g module <name> -p <app> [--with-repository]`: no `module.go`; `garmi g wire` infers `module_gen.go` (providers are exported `New*` functions, controllers are types with `//go:route` methods, imports follow Go imports) and generates field-assigning constructors for controllers, `*Service` types and `//go:provide` types in `new_gen.go`. Export with `//go:expose` on a constructor or type. `--explicit` writes a hand-written `module.go` instead |
| Controller / service | `garmi g controller\|service <name> -p <app> -m <module>` |
| Middleware (guard, interceptor, exception filter) | `garmi g middleware <name> -p <app> -m <module> [--template basic\|guard\|recover]`; attach app-wide with `router.Use(container.X.Wrap)` before `RegisterRoutes`, or with a `//go:use X` (or `//go:use pkg.X`, exported from an imported module) comment on a controller type or `//go:route` method |
| Module settings | `garmi g config <module> -p <app> --key NAME:type[=default]` (string, int, bool, duration, url, secret; no default means required); constructors take the module's `Config` |
| Adapter for a port | `garmi g adapter <name> -p <app> -m <module> --port <Port> [--http] [--replace]`: stubs return `errors.ErrUnsupported` until written; never a generic provider |
| Page | `garmi g page <path> -p <web-app> [--ts]` |
| Repository | `garmi g repository <module> -p <app> --engine=sqlc\|ent\|gorm` |
| Migration | `garmi g migration <name> -p <app>` |
| GraphQL | `garmi g graphql <name> -p <app>` |
| WASM island | `garmi g wasm-component <name> -p <web-app>` |
| Wiring | `garmi g wire -p <app> [--explain]`; `--explain` says why each inferred entry exists |
| Formatting | `garmi fmt [-p <project>] [--check]`: goimports on hand-written Go files |

- Always preview with `--dry-run` first. Generators refuse to overwrite files that differ;
  `--force` overwrites. Generated files (`wire_gen.go`, `routes_gen.go`, `module_gen.go`,
  `new_gen.go`) are regenerated in place and must not be edited. Write only behaviour: no
  `module.go`, no constructor that only assigns fields; write `New<Type>` by hand only when it
  validates, sets defaults or returns an error.
- `.gox` pages need no frontmatter by default: the layout is the folder's, then `main`
  (`layout: none` opts out), and a `<script lang="ts">` block implies `script: ts`. List
  `platforms` only to ship a page to mobile.
- Through MCP, call `generator_invoke` with `dryRun: true` first.
- After generating: `go build ./... && garmi lint boundaries && garmi graph --validate`.
