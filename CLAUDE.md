@AGENTS.md

# CLAUDE.md — operational runbook for AI agents

Architecture lives in `project.md`; shared rules are in `AGENTS.md` (imported above). This file
tells you **which command to run for which intent** and **what never to do**. Commands marked
with a later phase do not exist yet. Do not invent them; say which phase delivers them.

## Commands by intent

| Intent | Command | Phase |
|---|---|---|
| Build everything | `go build ./...` | 1 |
| Run unit tests | `go test ./...` (libraries: `go test ./pkg/...`) | 1 |
| Regenerate .gox golden files | `go test ./pkg/gox -run Golden -update` | 1 |
| See CLI commands | `go run ./cmd/garmi --help` | 1 |
| Print CLI version | `go run ./cmd/garmi version` | 1 |
| Create a workspace | `garmi new <ws> [--ai=claude,cursor,copilot,codex]` | 2 |
| Add an app or library | `garmi g app <name> [--kind=api\|web\|lib]` | 2 |
| Add a page / migration | `garmi g page <path> -p <app>`, `garmi g migration <name> -p <app>` | 2 |
| Add a feature module | `garmi g module <name> [--with-repository]` | 2 |
| Add a controller / service / page | `garmi g controller\|service\|page <name>` | 2 |
| Add a repository | `garmi g repository <name> --engine=sqlc\|ent\|gorm` | 2 |
| Generate explicit DI wiring | `garmi g wire` | 2 |
| Build / test a project | `garmi run build\|test [project]` (`--skip-cache`, `--watch`) | 2 |
| Check `.gox` pages, write SSR manifest | `garmi run ssr [project]` | 2 |
| List projects and tasks | `garmi list` | 2 |
| What does my change affect? | `garmi affected --base=main --explain` | 2 |
| Inspect the project graph | `garmi graph [--dot\|--json]`, `garmi graph deps\|rdeps <p>` | 2 |
| Validate graph vs project.yaml | `garmi graph --validate` | 2 |
| Check module boundaries | `garmi lint boundaries` | 2 |
| Cache health | `garmi cache stats\|clean\|verify` | 2 |
| Toolchain check | `garmi doctor` | 2 |
| Typecheck Go + .gox | `garmi run typecheck` | 2 |
| Typecheck .gox TS blocks + .ts | `garmi run typecheck` (`--no-typecheck` skips TS) | 3 |
| Compile `script: ts` pages to JS | `garmi run ssr` (writes `dist/ssr/ts`) | 3 |
| Dev server with HMR | `garmi run serve [app]` (Air + SSE HMR + island rebuilds) | 3 |
| Add a GraphQL schema | `garmi g graphql <name> -p <app>`, then `garmi run graphql <app>` | 3 |
| Add a WASM island / build islands | `garmi g wasm-component <name> -p <app>`, `garmi run wasm` (TinyGo) | 3 |
| Provision / refresh AI files | `garmi ai init [--targets=…]`, `garmi ai sync [--check]` | 3 |
| Packs, status, AI health | `garmi ai add\|remove <pack>`, `garmi ai status`, `garmi ai doctor` | 3 |
| Start MCP server | `garmi ai mcp [--http addr]` | 3 |
| Create a mobile app sharing web pages | `garmi mobile init <name> --web <webapp> [--app-id=…]` | 4 |
| Mobile prerequisites | `garmi mobile doctor [--platform ios\|android]` | 4 |
| Preview / build / run on device | `garmi mobile dev\|build\|run --platform ios\|android [project]` | 4 |
| Native lib / GOX UI / Flutter bridge | `garmi g mobile-lib\|mobile-native\|interop-flutter <name>` | 4 |
| Migrate NestJS / Express / Next.js | `garmi g migrate <src> --from=nestjs\|express\|nextjs -p <app>` | 4 |

## Never do this

- Never resolve dependencies by reflection or a runtime container. Constructor injection only.
- Never use `go.uber.org/fx` for providers. It is used only for `OnStart`/`OnStop` hooks in
  `pkg/modkit/lifecycle.go`.
- Never add runtime decorators or struct-tag-driven injection.
- Never put a transaction in `context.Context` or create ambient/proxy transactions. Pass
  `uow.Session` explicitly.
- Never write a generic `BaseRepository[T]`. Write feature-specific repository interfaces.
- Never create `domain/`, `application/`, `infrastructure/` directory trees (Hexagonal Lite only).
- Never import another feature's implementation files. Use its exported port.
- Never import a feature from `pkg/platform`. Never import `internal/` from `pkg/`.
- Never use Go's `plugin` package. Plugins are `garmi-*` binaries over JSON/stdio.
- Never fake a missing toolchain (TinyGo, tsgo, gqlgen, Xcode, NDK). Return the named
  `Err…NotAvailable`/`Err…NotInstalled` error with guidance.
- Never use `script: ts` on performance-sensitive pages.
- Never ship a page to mobile implicitly: list `platforms: [web, ios, android]` in its frontmatter.
- Never call native APIs except through an injected `mobile.Capabilities`; handle
  `ErrCapabilityNotAvailable` instead of assuming a capability exists.
- Never hand-edit files managed by `garmi ai sync` (listed in `garmi-ai.lock`). Edit
  `garmi-ai.yaml` or the pack, then re-sync.
- Never run `garmi ai sync` in the Garmi repository itself; it is for workspaces.
- Never update golden files without reviewing the diff.

## `.gox` frontmatter contract

```yaml
---
script: go          # go (default) | ts (opt-in; slower; goja runtime; TS 7.1 mapper)
engine: scriggo     # scriggo (default) | quicktemplate | templ
ssr: true           # bool (default true)
wasm: counter       # optional island name, must be a Go identifier
layout: main        # optional layout name (layouts/<name>.gox)
platforms: [web]    # web (default) | ios | android  (mobile apps load only listed pages)
---
```

- Body: HTML with `{% statement %}`, `{{ expression }}` and `{# comment #}` blocks.
- Unknown frontmatter keys are errors; omitted keys take the defaults shown.
- TypeScript goes only in `<script lang="ts">` blocks, and only when `script: ts`.
- With a layout, the layout calls `{{ Content() }}` where the page body goes.
- quicktemplate and templ are code-generated. Rendering them at runtime returns
  `gox.ErrRequiresCodegen`; run the `ssr-build` executor (`garmi run ssr`). Page `x-y.gox`
  becomes `XY(p XYProps)`; write `XYProps` by hand in the same package.

## Module scaffolding checklist

1. Create the feature package with a `ModuleDef` returned by `Module.Def()`.
2. Define domain types and the **port** (repository interface) in the package.
3. Add the **adapter** (sqlc by default) in a separate file in the same package.
4. Write constructors: `NewXRepository(db uow.DBTX…)`, `NewXService(repo XRepository, work uow.UnitOfWork)`.
5. List constructors in `Providers`, controllers in `Controllers`, public API in `Exports`.
6. Add the module to its importers' `Imports`; never reach past `Exports`.
7. Annotate controller methods with `//go:route METHOD /path/:param`.
8. Run `garmi g wire -p <app>`; values the app supplies go in `type Externals struct` in `cmd/<app>/main.go`.
9. Register lifecycle work as `modkit.Hook{OnStart, OnStop}`.
10. Run `go build ./... && go test ./...`, then `garmi lint boundaries` and `garmi graph --validate`.

## AI target paths

| Target | Paths |
|---|---|
| Claude Code | `.claude/skills/<name>/SKILL.md`, `.claude/agents/<name>.md`, `.claude/rules/`, `CLAUDE.md` (may `@AGENTS.md`) |
| Cursor | `.cursor/skills/<name>/SKILL.md`, `.agents/skills/`, `.cursor/agents/<name>.md`, `.cursor/rules/*.mdc`, `AGENTS.md` |
| Copilot | `.github/agents/*.agent.md`, `.github/skills/`, discovers `.claude/skills/` and `.agents/skills/`, `.github/copilot-instructions.md` |
| Codex | `.agents/skills/<name>/SKILL.md`, `.codex/agents/<name>.toml`, `AGENTS.md` |

## MCP tools (`garmi ai mcp`)

| Tool | Purpose |
|---|---|
| `workspace_graph` | Project graph as JSON |
| `affected_projects` | Affected projects for a base ref, with reasons |
| `task_runner` | Run a task; **rejects any task not declared in the project's `project.yaml`** |
| `cache_status` | Cache stats and per-task hit/miss |
| `generator_invoke` | Run a `garmi g …` generator (supports dry run) |
| `typecheck_gox` | TS diagnostics for `.gox` files, mapped to `.gox` line/column |
| `resolve_types` | Type information at a `.gox` position |

## When in doubt

- Architecture question → `project.md` (sections 3–8). It wins over this file.
- "Where does this code go?" → in the feature package: port next to the domain types, adapter
  in a sibling file, wiring in `cmd/<app>/`.
- "Should I add an abstraction?" → probably not. Copy a little instead.
- "Is this command available?" → check the Phase column above.
- A toolchain is missing → report the `Err…` message and stop. Don't work around it.
- Before you finish: `go build ./... && go vet ./... && go test ./...`.
