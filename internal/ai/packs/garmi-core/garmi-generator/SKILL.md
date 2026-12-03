---
name: garmi-generator
description: Use Garmi code generators (garmi g app|resource|module|controller|service|page|repository|migration|wire|graphql|wasm-component) safely with dry runs and conflict detection. Use before hand-writing boilerplate in a Garmi workspace.
---

# Garmi generators

| Need | Command |
|---|---|
| Workspace | `garmi new <dir> [--ai=claude,cursor,copilot,codex]` |
| App or library | `garmi g app <name> [--kind api\|web\|lib]` |
| Wired CRUD feature | `garmi g resource <name> -p <app> [--web <web-app>]`: MVC pages in a web app, a JSON API in an api app; `--web` adds pages in a web app that call the api. It runs `garmi g wire` itself |
| Feature module | `garmi g module <name> -p <app> [--with-repository]` |
| Controller / service | `garmi g controller\|service <name> -p <app> -m <module>` |
| Page | `garmi g page <path> -p <web-app>` |
| Repository | `garmi g repository <module> -p <app> --engine=sqlc\|ent\|gorm` |
| Migration | `garmi g migration <name> -p <app>` |
| GraphQL | `garmi g graphql <name> -p <app>` |
| WASM island | `garmi g wasm-component <name> -p <web-app>` |
| Wiring | `garmi g wire -p <app>` |

- Always preview with `--dry-run` first. Generators refuse to overwrite files that differ;
  `--force` overwrites. Generated files (`wire_gen.go`, `routes_gen.go`) are regenerated
  in place and must not be edited.
- Through MCP, call `generator_invoke` with `dryRun: true` first.
- After generating: `go build ./... && garmi lint boundaries && garmi graph --validate`.
