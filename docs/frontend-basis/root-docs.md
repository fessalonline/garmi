.gtx Framework — Complete Spec File Set
Below is the complete file tree, followed by the full content of every file. Create these as-is; they form the canonical spec set. Files marked 🆕 are new from the finalization round; files marked 📝 are updated from the originals you uploaded; files marked ✅ are unchanged from the originals.

text
gtx/
├── README.md                                🆕
├── DECISIONS.md                             🆕
├── AGENTS.md                                📝
├── specs/
│   ├── 01-philosophy-and-rules.md           🆕
│   ├── 02-file-format.md                    📝
│   ├── 03-component-model.md                🆕
│   ├── 04-template-syntax.md                📝
│   ├── 05-yield-and-composition.md          🆕
│   ├── 06-styles.md                         🆕
│   ├── 07-ssr-and-hydration.md              📝
│   ├── 08-go-to-js-transpiler.md            🆕
│   ├── 09-dependency-resolution.md          🆕
│   ├── 10-mcp-server.md                     🆕
│   ├── 11-routing.md                        ✅
│   ├── 12-forms.md                          ✅
│   ├── 13-diagnostics.md                    🆕
│   ├── 14-cli-and-pipeline.md               📝
│   ├── 15-project-structure.md              📝
│   ├── 16-platform-overrides.md             🆕
│   └── 17-backend-boundary.md               🆕
├── schemas/
│   ├── gtx.schema.json                      🆕
│   ├── manifest.schema.json                 🆕
│   └── diagnostic.schema.json               🆕
├── runtime/
│   ├── gtx-runtime-api.md                   🆕
│   └── gtx-go-api.md                        🆕
└── examples/
    ├── counter.gtx                          🆕
    ├── tabs.gtx                             🆕
    └── login-form.gtx                       🆕
README.md
markdown
# `.gtx` — Go TypeScript eXtended

A pure-Go, single-binary full-stack framework for web, native mobile, and REST APIs. `.gtx` files are single-file components authored in **TypeScript** or **Go**, sharing one template grammar, one reactive model, and one build pipeline. **No Node.js. No npm. No `node_modules`.** One binary does everything.

## At a glance

- **File format:** `.gtx` — one file, one client component
- **Languages:** TypeScript (`<script type="ts">`) **or** Go (`<script type="go">`), one per file
- **Compiler:** `tsgo` (TypeScript 7.1, Go API) + Go→JS transpiler + esbuild (Go API)
- **Modes:** `api` (REST), `spa` (universal SPA), `mvc` (full-stack SSR), `mobile` (native Android/iOS)
- **Routing:** explicit `routes.go` DSL
- **Styles:** pure CSS, scoped by default
- **Composition:** `<yield />` with scoped slots
- **Tooling:** `gtx` CLI + MCP server + LSP

## Quick start

```bash
gtx new myapp --mode=fullstack
cd myapp
gtx dev --app=web
Why .gtx?
Zero Node.js. The entire toolchain is one Go binary. No npm install. No lockfile resolution in JavaScript.

One mental model. TS and Go authoring use identical primitives. signal, computed, input, output, resource, context, yield — same names, same semantics, different syntax.

Enterprise-ready. Explicit route trees. Composable feature modules. OpenAPI 3.1 generation. Typed SDKs. LSP. MCP for AI agents.

AI-native. Flat top-level declarations (no class, no this, no method receivers). Explicit () getters. Deterministic <yield /> rules. Full MCP server with scaffolding and diagnostics.

Documentation map
Spec	Content
DECISIONS.md	Single source of truth for every architectural decision
AGENTS.md	AI agent operating instructions
01-philosophy-and-rules.md	Golden rules, non-negotiables
02-file-format.md	.gtx sections, syntax
03-component-model.md	Flat top-level, primitives, lifecycle
04-template-syntax.md	Bindings, control flow, expressions
05-yield-and-composition.md	<yield />, scoped yields, groups
06-styles.md	Pure CSS, scoping, :host, :deep
07-ssr-and-hydration.md	SSR, islands, state serialization
08-go-to-js-transpiler.md	Go client script → ES2026
09-dependency-resolution.md	gtx.mod, gtx.lock, caching
10-mcp-server.md	MCP tools, resources, prompts
11-routing.md	routes.go DSL, primitives, navigation
12-forms.md	createForm, validators, field arrays
13-diagnostics.md	Full GTX* code catalog
14-cli-and-pipeline.md	Commands, six-stage pipeline
15-project-structure.md	Directory conventions
16-platform-overrides.md	.web.gtx, .android.gtx, .ios.gtx
17-backend-boundary.md	Deferred backend decisions
License
TBD.

text

---

## `DECISIONS.md`

```markdown
# `.gtx` Framework — Decision Log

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

**Decision:** Every reactive identifier in `<template>` uses `()` — `{{ count() }}`, `@if (isActive())`. Exception: `[(prop)]="sig"` two-way bindings.
**Rationale:** Unambiguous signal detection. No auto-unwrap rules.
**Diagnostic:** `GTX104` when omitted.
**Supersedes:** Earlier auto-unwrap proposal.

### D-005 — `<yield />` with scoped slots

**Decision:** Composition uses `<yield />`, not `<slot>`. Extended with:
- Positional: `<yield />`, `<yield #1 />`, `<yield $"name" />`
- Grouped: `<yield-group $"name">...</yield-group>`
- Scoped: `<yield [item]="item" />` + `@yield (item) { ... }`

**Rationale:** Deterministic arity rules; scoped yield replaces React `cloneElement` / render props.
**Diagnostics:** `GTX105`, `GTX107`–`GTX109`.

### D-006 — Pure CSS only

**Decision:** `<style type="css">` only. No SCSS, no Less, no preprocessors.
**Rationale:** Maintains single-binary constraint. No Node-based preprocessors exist for Go.
**Removed:** `type="scss"` / `type="less"` (`GTX210`), `:global(...)` (`GTX211`), third-party `@import` (`GTX212`).
**Supported escape hatches:** `:host`, `:deep()`, `<style global>`, CSS custom properties for tokens.

### D-007 — Four modes

**Decision:**

| Mode | Purpose | SSR | Client JS |
|---|---|---|---|
| `api` | REST/RPC backend | n/a | none |
| `spa` | Universal SPA | ✅ Go pages | ✅ |
| `mvc` | Full-stack SSR | ✅ Go pages | ✅ islands |
| `mobile` | Native Android/iOS | n/a | none (native) |

**Rationale:** `api` and `mvc` need server code; full-stack framework requires SSR.
**Supersedes:** Earlier "both languages client-only, no server" decision.

### D-008 — SPA mode supports SSR

**Decision:** `spa` mode defaults to SSR (Go pages) with `--no-ssr` opt-out.
**Rationale:** SEO, perceived performance, consistency with `mvc`.
**Constraint:** SSR only for Go-scripted pages. TS pages are `client:only`.

### D-009 — Go→JS transpilation

**Decision:** `<script type="go">` compiles to **both** Go (for SSR) and ES2026 (for client). The transpiler supports a defined subset.
**Rationale:** Go-authored components must hydrate and run client-side.
**Rejected:** Embedding a JS engine (goja, QuickJS) — too slow, too large.
**Runtime:** `@framework/gtx-runtime` (~15KB gzip) shared between TS and Go modes.
**Diagnostics:** `GTX220`–`GTX225`.

### D-010 — Dependency resolution

**Decision:** Pure-Go resolver. `gtx.mod` + `gtx.lock`. No `node_modules`, no npm.
**v1 scope:** `@framework/*` (from binary) + local modules only. No third-party.
**v2 (deferred):** Third-party registry with content-addressed cache.
**Diagnostics:** `GTX230`–`GTX232`.

### D-011 — MCP server

**Decision:** `gtx mcp` subcommand. stdio + HTTP/SSE transports.
**Tools:** scaffold, check, explain, fix, build, list, info, validate.
**Resources:** manifests (components, routes, tokens), schemas, golden rules, error codes.
**Prompts:** create-component, debug-diagnostic, migrate (react/vue/angular).

### D-012 — Explicit Go routing

**Decision:** `routes.go` with `router.Define`, `router.Get`, `router.Layout`, `router.Group`, `router.Mount`, `router.Api`.
**Rationale:** Type-safe route params, middleware composition, IDE navigation.
**Rejected:** File-system routing — less flexible, unfamiliar to Go devs.
**Supersedes:** Earlier `routes/**/*.gtx` proposal.

### D-013 — Component tag resolution

**Decision:** `components/**/*.gtx` → PascalCase tag automatically. Platform overrides `.web.gtx` / `.android.gtx` / `.ios.gtx` take precedence. Override must have identical interface.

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
- Param count must match provider binding count (`GTX108`)
- `@yield` params isolated from consumer outer scope (`GTX109`)
- Mixed plain children and `@yield` blocks allowed per-slot

**Rationale:** Replaces React `cloneElement` / render props with a type-safe, statically-analyzable equivalent.

## Deferred to backend round

See [specs/17-backend-boundary.md](specs/17-backend-boundary.md).

## Superseded / deprecated

- **`.fw` extension** → `.gtx` (D-001)
- **`export class` / reactive struct** → flat top-level (D-003)
- **Auto-unwrap signals** → explicit `()` (D-004)
- **`<slot>`** → `<yield />` (D-005)
- **SCSS/Less support** → pure CSS (D-006)
- **"Both languages client-only, no server"** → four modes with SSR (D-007, D-008)
- **File-system routing** → `routes.go` (D-012)
AGENTS.md
markdown
# AGENTS.md — AI Agent Instructions for `.gtx`

You are authoring `.gtx` files. This file is your operating manual. Read it before writing any code.

## Golden rules (violations are compile errors)

1. **No `class` in TypeScript scripts.** Use `const`, `let`, `function`. → `GTX101`
2. **No reactive structs in Go scripts.** Use `var` and `func`. Plain data structs are OK. → `GTX102`
3. **No `this.` in TS, no method receivers in Go.** Reference declarations by bare name. → `GTX103`
4. **Every reactive identifier in templates needs `()`.** `{{ count() }}`, `@if (isActive())`. Exception: `[(prop)]="sig"`. → `GTX104`
5. **`track` is mandatory on `@for`.** `@for (x of items(); track x.id)`. → `GTX106`
6. **Never use `func init()` in Go scripts.** Use `func initComponent()`. → `GTX201`
7. **Pure CSS only.** No SCSS, Less, or preprocessors. → `GTX210`
8. **One language per file.** TS or Go — not both. → `GTX-SYN-004`
9. **`<template>` is mandatory.** → `GTX104` (envelope)
10. **Required inputs must be supplied by every parent.** → `GTX107`

## Template grammar quick reference

```html
<!-- Interpolation -->
{{ count() }}

<!-- Property binding -->
[disabled]="isBusy()"
[user]="currentUser()"
[class.active]="isActive()"
[style.color]="accent()"
[attr.aria-selected]="isActive()"

<!-- Events -->
(click)="save($event)"
(keydown.enter)="submit()"
(submit.prevent)="onSubmit()"

<!-- Two-way -->
[(value)]="username"

<!-- Control flow -->
@if (cond()) { } @else if (cond2()) { } @else { }
@for (item of items(); track item.id) { } @empty { }
@switch (role()) { @case ('admin') { } @default { } }
@let total = items().reduce((s, i) => s + i.price, 0);

<!-- Defer -->
@defer (on viewport; prefetch on idle) { } @placeholder { } @loading { } @error { }

<!-- Composition -->
<Card>plain children</Card>
<Card><yield-group $"header"><Logo /><Nav /></yield-group></Card>
<DataList [items]="rows()">@yield (item, index) { <p>{{ item.name }}</p> }</DataList>
Component structure
text
my-component.gtx
├── <script type="ts" | "go">   ← flat top-level declarations
├── <template>                   ← markup, bindings, control flow
├── <style>                      ← pure CSS, scoped
└── <meta>                       ← pages only
File naming and tags
components/user-card.gtx → <UserCard> (auto-registered)

components/ui/tab-button.gtx → <TabButton>

Platform overrides: .web.gtx, .android.gtx, .ios.gtx

pages/home-page.gtx → registered in routes.go, not auto-registered as a tag

Role rules
Location	Role	Constraint
components/**/*.gtx	Component	No <meta>
pages/**/*.gtx	Page	May use <meta>
routes.go	Route tree	Not a .gtx file
Script primitives (identical across TS and Go)
What you want	TypeScript	Go
Required prop	input.required<T>()	gtx.InputRequired[T]()
Optional prop	input<T>(default)	gtx.Input[T](default)
Local state	signal<T>(init)	gtx.Signal[T](init)
Derived	computed(() => ...)	gtx.Computed(func() T { ... })
Side effect	effect(() => { ... })	gtx.Effect(func() { ... })
Emit event	output<T>() → .emit(v)	gtx.Output[T]() → .Emit(v)
Async data	resource(src, fn)	gtx.Resource(src, fn)
Context	createContext<T>('k')	gtx.CreateContext[T]("k")
Lifecycle
typescript
function init()     { /* before render */ }
function mounted()  { /* after mount */ }
function destroy()  { /* cleanup */ }
go
func initComponent() { /* before render */ }
func mounted()       { /* after mount */ }
func destroy()       { /* cleanup */ }
What does NOT exist
Do not use:

useState, useEffect, ref, reactive (React/Vue primitives)

@Component, @Input, @Output (Angular decorators)

ngOnInit, ngOnChanges, mounted() from Vue

this. or method receivers

class or reactive structs

<slot> (use <yield />)

v-if, v-for, *ngIf, *ngFor, onClick={} (JSX)

<loader>, getServerSideProps, 'use client'

node_modules or import 'some-npm-package'

os, syscall, reflect, unsafe in Go client scripts

When uncertain
Run gtx check — diagnostics are cheaper than guessing.

Use gtx mcp tools — gtx.info.component returns the exact API surface.

Match the primitives table above — they are the only allowed names.

Before you submit
□ One language per file
□ No class / no reactive struct
□ No this. / no receivers
□ Every reactive identifier in template has ()
□ track on every @for
□ Every required input supplied by parent
□ <template> present
□ Pure CSS only
□ gtx check passes