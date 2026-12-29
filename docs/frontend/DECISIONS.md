# Garmi `.gtx` — Decision Log

> **Status: design proposal.** These decisions describe the planned `.gtx` frontend module. They
> take effect for Garmi only after an ADR in `docs/adr/` accepts them; until then `.gox`
> ([`project.md`](../../project.md) §5) is the shipped frontend.

Single source of truth for every architectural decision taken. Each entry is immutable once confirmed — future changes are recorded as new entries with a supersede reference.

## Locked decisions

### D-001 — File extension: `.gtx`

**Decision:** `.gtx` — *Go TypeScript eXtended*.
**Rationale:** Distinct from `.tsx` (avoids collision), carries both language signals, no conflict with Glimmer's `.gts`, short enough for filesystem listings.
**Supersedes:** `.fw` (earlier working name).

### D-002 — Two authoring languages, one artifact

**Decision:** `<script type="ts">` and `<script type="go">` are mutually exclusive per file. Both compile to ES modules that run in the browser.
**Rationale:** Polyglot for developer preference, unified output for the runtime.
**Constraint:** `GTX101`–`GTX103` enforce uniform shape across both languages.

### D-003 — No `class`, no reactive `struct`

**Decision:** Flat top-level declarations only.
- **TS:** `const`, `let`, `function`
- **Go:** `var`, `func` (plain data-shape structs allowed, hoisted to package scope)
- **Forbidden:** `export class` in TS; structs with `gtx.Signal` / `gtx.Input` / `gtx.Output` / `gtx.Computed` fields in Go.

**Rationale:** Removes `this.` / receiver confusion that trips AI agents. Compiler lifts declarations into per-instance scope internally.
**Supersedes:** Earlier class/struct proposal.

### D-004 — Explicit `()` in templates

**Decision:** Every reactive identifier in `<template>` uses `()` in TypeScript (`{{ count() }}`, `@if (isActive())`) and explicit `.Get()` in Go (`{{ count.Get() }}`, `@if (isActive.Get())`). Exception: `[(prop)]="sig"` two-way bindings.
**Rationale:** Unambiguous signal detection. No auto-unwrap rules.
**Diagnostic:** `GTX104` when omitted.
**Supersedes:** Earlier auto-unwrap proposal.

### D-005 — `<yield />` with scoped slots

**Decision:** Composition uses `<yield />`, not `<slot>`. Extended with:
- Positional: `<yield />`, `<yield #1 />` (deprecated), `<yield $"name" />`
- Grouped: `<yield-group $"name">...</yield-group>`
- Scoped: `<yield [item]="item" />` + `@yield (item) { ... }`

**Rationale:** Deterministic arity rules; scoped yield replaces React `cloneElement` / render props.
**Diagnostics:** `GTX105`, `GTX107`–`GTX109`, `GTX-SYN-005`, `GTX-SYN-006`.

### D-006 — Pure CSS only

**Decision:** `<style type="css">` (or omitted) only. No SCSS, no Less, no preprocessors.
**Rationale:** Maintains single-binary constraint. No Node-based preprocessors exist for Go.
**Removed:** `type="scss"` / `type="less"` (`GTX210`), `:global(...)` (`GTX211`), third-party `@import` (`GTX212`).
**Supported escape hatches:** `:host`, `:deep()`, `<style global>`, CSS custom properties for tokens.

### D-007 — Four modes

**Decision:**

| Mode | Purpose | SSR | Client JS |
|---|---|---|---|
| `api` | REST/RPC backend | n/a | none |
| `spa` | Universal SPA | ✅ Go pages | ✅ |
| `mvc` | Full-stack SSR (default) | ✅ Go pages | ✅ islands |
| `mobile` | Native Android/iOS | n/a | none (native) |

**Rationale:** `api` and `mvc` need server code; Garmi, as a full-stack framework, requires SSR.
**Scaffolding:** `gtx new --mode=fullstack` scaffolds a monorepo with one app per mode. It is a scaffold option, not a build mode.
**Supersedes:** Earlier "both languages client-only, no server" decision.

### D-008 — SPA mode supports SSR

**Decision:** `spa` mode defaults to SSR (Go pages) with `--no-ssr` opt-out.
**Rationale:** SEO, perceived performance, consistency with `mvc`.
**Constraint:** SSR only for Go-scripted pages. TS pages are `client:only`.

### D-009 — Go→JS transpilation

**Decision:** `<script type="go">` compiles to **both** Go (for SSR) and ES2026 (for client). The transpiler supports a defined subset.
**Rationale:** Go-authored components must hydrate and run client-side.
**Rejected:** Embedding a JS engine (goja, QuickJS) — too slow, too large.
**Runtime:** `@garmi/gtx-runtime` (~15KB gzip) shared between TS and Go modes.
**Diagnostics:** `GTX220`–`GTX225`.

### D-010 — Dependency resolution

**Decision:** Pure-Go resolver. `gtx.mod` + `gtx.lock`. No `node_modules`, no npm.
**v1 scope:** `@garmi/*` and `github.com/fessalonline/garmi/pkg/gtx/...` (from binary) + local modules only. No third-party.
**v2 (deferred):** Third-party registry with content-addressed cache.
**Diagnostics:** `GTX230`–`GTX232`.

### D-011 — MCP server

**Decision:** `gtx mcp` subcommand. stdio + HTTP/SSE transports.
**Tools:** scaffold (`gtx.scaffold.component`, `gtx.scaffold.page`, `gtx.scaffold.route`), `gtx.check`, `gtx.explain`, `gtx.fix`, `gtx.build`, list (`gtx.list.components`, `gtx.list.routes`, `gtx.list.tokens`), `gtx.info.component`, `gtx.validate.snippet`.
**Resources:** manifests (`gtx://manifest/components`, `gtx://manifest/routes`, `gtx://manifest/tokens`), schema (`gtx://schema/gtx`), golden rules (`gtx://docs/golden-rules`), error codes (`gtx://docs/error-codes`).
**Prompts:** `gtx.create-component`, `gtx.debug-diagnostic`, `gtx.migrate.react` / `gtx.migrate.vue` / `gtx.migrate.angular`.
See [specs/10-mcp-server.md](specs/10-mcp-server.md).

### D-012 — Explicit Go routing

**Decision:** `routes.go` with `router.Define`, `router.Get`, `router.Post`, `router.Api`, `router.Layout`, `router.Group`, `router.Mount`, `router.Use`, `router.ErrorBoundary`, `router.WithConfig`, `router.MobileStack`, `router.MobileTabs`.
**Rationale:** Type-safe route params, middleware composition, IDE navigation.
**Rejected:** File-system routing — less flexible, unfamiliar to Go devs.
**Supersedes:** Earlier `routes/**/*.gtx` proposal.
**Diagnostics:** `GTX110` (page component not found). Further route validation codes are deferred with the DSL's final shape ([17-backend-boundary.md](specs/17-backend-boundary.md)).

### D-013 — Component tag resolution

**Decision:** `components/**/*.gtx` → PascalCase tag automatically. Platform overrides `.web.gtx` / `.android.gtx` / `.ios.gtx` take precedence. Override must have identical interface (`GTX002`).

### D-014 — Lifecycle hooks

**Decision:**

| Hook | TS | Go | When |
|---|---|---|---|
| Before render | `function init()` | `func initComponent()` | SSR, client, mobile |
| After mount | `function mounted()` | `func mounted()` | Client, mobile |
| Cleanup | `function destroy()` | `func destroy()` | Client, mobile |

**Note:** Go uses `initComponent()` to avoid collision with package-level `func init()` (`GTX201`).

### D-015 — Reactivity primitives

**Decision:**

| Concept | TS | Go |
|---|---|---|
| Optional input | `input<T>(default)` | `gtx.Input[T](default)` |
| Required input | `input.required<T>()` | `gtx.InputRequired[T]()` |
| Signal | `signal<T>(init)` | `gtx.Signal[T](init)` |
| Computed | `computed(() => ...)` | `gtx.Computed(func() T { ... })` |
| Effect | `effect(() => ...)` | `gtx.Effect(func() { ... })` |
| Output | `output<T>()` | `gtx.Output[T]()` |
| Resource | `resource(source, loader)` | `gtx.Resource(source, loader)` |
| Context key | `createContext<T>('k')` | `gtx.CreateContext[T]("k")` |
| Provider | `provide(K, v)` | `gtx.Provide(K, v)` |
| Consumer | `inject(K)` | `gtx.Inject(K)` |

### D-016 — `<yield />` scoped data passing

**Decision:** Provider binds via `<yield [prop]="expr" />`; consumer receives via `@yield (prop) { ... }`.
**Rules:**
- Params are plain values, not signals
- Param count and types must match provider bindings (`GTX105`, `GTX108`)
- `@yield` params isolated from consumer outer scope (`GTX109`)
- Named slot content must be wrapped in `<yield-group $"name">` (`GTX-SYN-005`, `GTX-SYN-006`)
- Mixed plain children and `@yield` blocks are allowed per slot

**Rationale:** Replaces React `cloneElement` / render props with a type-safe, statically-analyzable equivalent.

### D-017 — Client-only boundaries and page `<meta>`

**Decision:**
- TypeScript components are always `client:only`. Go components SSR by default unless marked `<script type="go" client:only>` or rendered inside a TS component / `@defer`.
- `<meta>` is allowed only in `pages/**/*.gtx` (`GTX-META-001`–`GTX-META-003`) and cannot be used in `components/**/*.gtx` or platform overrides.

### D-018 — v1.0 backend boundary

**Decision:** Server actions (`func action`), ORMs/database drivers, auth providers, and edge/Wasm runtimes are deferred past v1.0. Backend API handlers in `routes.go` use standard Go packages (`database/sql`, `net/http`) and must not import `.gtx` component packages.

See [specs/17-backend-boundary.md](specs/17-backend-boundary.md).

### D-019 — Garmi package names

**Decision:** The working namespace `framework` maps onto Garmi:
- TypeScript packages: `@garmi/core`, `@garmi/ui`, `@garmi/router`, `@garmi/forms`, `@garmi/design`, `@garmi/gtx-runtime`.
- Go packages live under `github.com/fessalonline/garmi/pkg/gtx` (`pkg/gtx`, `pkg/gtx/router`, `pkg/gtx/dom`, `pkg/gtx/format`, `pkg/gtx/forms`), and the toolchain packages under the same tree (`pkg/gtx/transpiler`, `pkg/gtx/deps`, `pkg/gtx/mcp`, `pkg/gtx/manifest`, `pkg/gtx/diagnostics`).

**Rationale:** One subtree keeps `.gtx` apart from the shipped `pkg/gox`, `pkg/routing` and `pkg/mobile` until an ADR decides how `.gtx` replaces `.gox`.

### D-020 — Web-only HTML is rejected on mobile

**Decision:** In `--mode=mobile`, raw web-only HTML tags (`<div>`, `<span>`, `<form>`, …) are rejected unless the component has a `.android.gtx` / `.ios.gtx` override or uses `@garmi/ui` primitives (`<View>`, `<Text>`, `<Button>`, `<TextInput>`, `<ScrollView>`, `<Image>`).
**Diagnostic:** `GTX111`. (The original drafts numbered this rule `GTX108`; that code now means a scoped-yield param mismatch, D-016.)

## Superseded / deprecated

- **`.fw` extension** → `.gtx` (D-001)
- **`export class` / reactive struct** → flat top-level (D-003)
- **Auto-unwrap signals** → explicit `()` in TS / `.Get()` in Go (D-004)
- **`<slot>`** → `<yield />` (D-005)
- **Numbered slots `<yield #n />`** → named slots `<yield $"name" />` (deprecated in v1, removed in v2)
- **SCSS/Less support** → pure CSS (D-006)
- **"Both languages client-only, no server"** → four modes with SSR (D-007, D-008)
- **File-system routing** → `routes.go` (D-012)
- **`<group>` slot grouping** → `<yield-group>` (D-005)
