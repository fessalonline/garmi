# `.gtx` — Go TypeScript eXtended

> **Status: design proposal.** This folder specifies `.gtx`, the planned frontend module of
> Garmi. Nothing here is implemented yet. The frontend that ships today is `.gox`
> ([`project.md`](../../project.md) §5), and `project.md` stays the source of truth until an
> ADR in [`docs/adr/`](../adr/) accepts `.gtx` and schedules the replacement of `.gox`.

Garmi is a pure-Go, single-binary full-stack framework for web, native mobile, and REST APIs. `.gtx` files are its single-file components, authored in **TypeScript** or **Go**, sharing one template grammar, one reactive model, and one build pipeline. **No Node.js. No npm. No `node_modules`.** One binary does everything.

## At a glance

- **File format:** `.gtx` — one file, one client component
- **Languages:** TypeScript (`<script type="ts">`) **or** Go (`<script type="go">`), one per file
- **Compiler:** `tsgo` (TypeScript 7.1, Go API) + Go→JS transpiler + esbuild (Go API)
- **Modes:** `api` (REST), `spa` (universal SPA), `mvc` (full-stack SSR, default), `mobile` (native Android/iOS)
- **Routing:** explicit `routes.go` DSL
- **Styles:** pure CSS, scoped by default
- **Composition:** `<yield />` with scoped slots
- **Tooling:** `gtx` CLI + MCP server + LSP

## Quick start

```bash
gtx new myapp --mode=fullstack
cd myapp
gtx dev --app=web
```

`--mode=fullstack` scaffolds a monorepo with one app per mode (`apps/api`, `apps/web`, `apps/portal`, `apps/mobile`); see [14-cli-and-pipeline.md](specs/14-cli-and-pipeline.md).

## Why `.gtx`?

- **Zero Node.js.** The entire toolchain is one Go binary. No `npm install`. No lockfile resolution in JavaScript.
- **One mental model.** TS and Go authoring use identical primitives. `signal`, `computed`, `input`, `output`, `resource`, `context`, `yield` — same names, same semantics, different syntax.
- **Enterprise-ready.** Explicit route trees. Composable feature modules. OpenAPI 3.1 generation. Typed SDKs. LSP. MCP for AI agents.
- **AI-native.** Flat top-level declarations (no `class`, no `this`, no method receivers). Explicit signal reads. Deterministic `<yield />` rules. Full MCP server with scaffolding and diagnostics.

## Package names

| Kind | Path |
|---|---|
| TypeScript packages | `@garmi/core`, `@garmi/ui`, `@garmi/router`, `@garmi/forms`, `@garmi/design`, `@garmi/gtx-runtime` |
| Go packages | `github.com/fessalonline/garmi/pkg/gtx` and its sub-packages `router`, `dom`, `format`, `forms` |
| Toolchain packages | `pkg/gtx/transpiler`, `pkg/gtx/deps`, `pkg/gtx/mcp`, `pkg/gtx/manifest`, `pkg/gtx/diagnostics` |

## Documentation map

| Spec | Content |
|---|---|
| [DECISIONS.md](DECISIONS.md) | Single source of truth for every architectural decision |
| [AGENTS.md](AGENTS.md) | AI agent operating instructions |
| [01-philosophy-and-rules.md](specs/01-philosophy-and-rules.md) | Golden rules, non-negotiables |
| [02-file-format.md](specs/02-file-format.md) | `.gtx` sections, syntax |
| [03-component-model.md](specs/03-component-model.md) | Flat top-level, primitives, lifecycle |
| [04-template-syntax.md](specs/04-template-syntax.md) | Bindings, control flow, expressions, UI primitives |
| [05-yield-and-composition.md](specs/05-yield-and-composition.md) | `<yield />`, scoped yields, groups |
| [06-styles.md](specs/06-styles.md) | Pure CSS, scoping, `:host`, `:deep` |
| [07-ssr-and-hydration.md](specs/07-ssr-and-hydration.md) | SSR, islands, state serialization |
| [08-go-to-js-transpiler.md](specs/08-go-to-js-transpiler.md) | Go client script → ES2026 |
| [09-dependency-resolution.md](specs/09-dependency-resolution.md) | `gtx.mod`, `gtx.lock`, caching |
| [10-mcp-server.md](specs/10-mcp-server.md) | MCP tools, resources, prompts |
| [11-routing.md](specs/11-routing.md) | `routes.go` DSL, loaders, actions, navigation |
| [12-forms.md](specs/12-forms.md) | `createForm`, validators, field arrays |
| [13-diagnostics.md](specs/13-diagnostics.md) | Full `GTX*` code catalog |
| [14-cli-and-pipeline.md](specs/14-cli-and-pipeline.md) | Commands, six-stage pipeline |
| [15-project-structure.md](specs/15-project-structure.md) | Directory conventions |
| [16-platform-overrides.md](specs/16-platform-overrides.md) | `.web.gtx`, `.android.gtx`, `.ios.gtx` |
| [17-backend-boundary.md](specs/17-backend-boundary.md) | Deferred backend decisions |
| [schemas/](schemas/) | `gtx.schema.json` (a parsed `.gtx` file), `manifest.schema.json` (component manifest), `diagnostic.schema.json` |
| [runtime/](runtime/) | `gtx-runtime-api.md` (JS runtime), `gtx-go-api.md` (Go API) |
| [examples/](examples/) | `counter.gtx`, `tabs.gtx`, `login-form.gtx`, and the context-driven [`context-tabs/`](examples/context-tabs/) set |
