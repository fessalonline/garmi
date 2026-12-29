# 14 — CLI and Compilation Pipeline

> **Status: design proposal** — see [`../README.md`](../README.md).

## CLI commands

| Command | Behavior |
|---|---|
| `gtx new <name> --mode=api\|spa\|mvc\|mobile\|fullstack` | Scaffold a project for one mode, or (`fullstack`) a monorepo with one app per mode |
| `gtx dev --app=<name>` | Incremental in-memory tsgo snapshots, esbuild rebuilds, Go server hot restart (`api`/`mvc`), or Android/iOS emulator live reload (`mobile`) |
| `gtx build --app=<name> --mode=api\|spa\|mvc\|mobile [--platform=android\|ios]` | Production artifact (Go API binary, static SPA dist, embedded MVC binary, or Android/iOS package) |
| `gtx check` | Structural validation (`GTX001`–`GTX111`), Go type-checking, and tsgo `<template>` verification across all apps |
| `gtx lsp` | Unified language server: `gopls` plus tsgo content mappers for `.gtx` diagnostics, hover types and completions across Web, API and Mobile |
| `gtx mcp` | MCP server (stdio / HTTP) |
| `gtx migrate <framework>` | Lower React/Vue/Angular patterns to `.gtx` |
| `gtx routes` | Print route manifest |
| `gtx manifest` | Print component manifest |
| `gtx doctor` | Diagnose environment issues |

> These are the `.gtx` toolchain's commands as designed. How they map onto the existing
> `garmi` CLI ([`project.md`](../../../project.md) §9) is decided in the ADR that adopts `.gtx`.

## Six-stage pipeline

```text
[.gtx sources] + [apps/<app>/routes.go & packages/<feature>/routes.go] + [lib/**/*.go] + [lib/**/*.ts]
│
▼
Stage 1: Discovery + platform resolution + structural validation
│
├──→ Stage 2: Go SSR + API codegen (api, mvc; spa unless --no-ssr)
│
├──→ Stage 3: TypeScript compilation (tsgo) — for type="ts" scripts
│
├──→ Stage 3b: Go→JS transpilation — for type="go" scripts
│
├──→ Stage 4: Mobile codegen (mobile mode only)
│
▼
Stage 5: esbuild bundling (client code)
│
▼
Stage 6: Packaging
│
├── api: Go binary + openapi.json + typed client SDKs
├── spa (SSR, default): Go binary + //go:embed client assets
├── spa (--no-ssr): static dist/ (index.html + hashed JS/CSS chunks)
├── mvc: single Go binary + //go:embed assets & manifest
└── mobile: signed .apk/.aab + .ipa/.xcframework
```

## Stage 1 — Discovery

- Scan `components/**/*.gtx` recursively and map kebab-case files to PascalCase tags
- Resolve platform overrides (`.web.gtx`, `.android.gtx`, `.ios.gtx`) for the target platform; duplicates at the same precedence are `GTX001`
- Compile `pages/**/*.gtx` and `packages/<feature>/pages/*.gtx` into typed page descriptors (`pages.HomePage`, `userspages.UserDetailPage`) and validate them against `routes.go`
- Parse `.gtx` with a streaming block parser into AST nodes that keep exact byte offsets (`StartOffset`, `EndOffset`, `Line`, `Col`):
  - `ScriptBlock` (`lang`: `"ts"` | `"go"`, `rawCode`, `offset`)
  - `TemplateBlock` (`nodes`, `offset`)
  - `StyleBlock` (`lang`: `"css"`, `global`, `rawCSS`, `offset`)
  - `MetaBlock` (pages only)
- Enforce structural invariants (`GTX101`–`GTX111`)
- Discover `routes.go` per app
- Build component manifest

## Stage 2 — Go SSR and API codegen

For `api` and `mvc`, and for `spa` unless `--no-ssr`:

**API and SDKs** (when `routes.go` registers `router.Api(...)` handlers):
- Zero-reflection request binding: inspect the handler's typed input struct with `go/types` and emit a direct JSON decoder plus validation code for its struct tags (`validate:"required,email"`)
- Emit `openapi.json` (OpenAPI 3.1) and typed clients in Go (`packages/sdk/client.go`) and TypeScript (`@app/sdk/client.ts`) for `spa`, `mvc` and `mobile` apps

**SSR:**
- Lift top-level declarations into per-instance structs (`<name>.gtx.go`)
- Compile `<template>` into buffered `io.Writer` writes (`ctx.WriteString(...)`), escaping `{{ expr }}` with `html.EscapeString`
- Wrap `client:*` components in `<gtx-island>` and emit state serialization `<script type="application/gtx-state">` tags
- Emit `//go:embed` directives

## Stage 3 — TypeScript compilation (tsgo)

- Mount an in-memory virtual filesystem snapshot containing:
  - real project `.ts` files (`shared/tabs-context.ts`, `@garmi/core`, `@garmi/router`, `@garmi/ui`, generated `@app/sdk`)
  - virtual files synthesized from `.gtx` components: `.gtx/virtual/components/tab-button.gtx.ts` (logic + template checker) and `.gtx/virtual/components/tab-button.gtx.d.ts` (public inputs/outputs for cross-component checks)
- Append `__gtxTemplateCheck()` to each virtual `.ts` so every `[prop]`, `(event)`, `@if` and `{{ expr }}` is type-checked
- Register a tsgo content mapper per virtual file, mapping offsets back to exact `.gtx` spans for CLI errors and `gtx lsp`
- tsgo type-checks and emits ES2026 in memory

## Stage 3b — Go→JS transpilation

- Parse `<script type="go">` with `go/parser`
- Type-check against subset
- Emit ESM importing from `@garmi/gtx-runtime`
- Source maps back to `.gtx` spans
- See [08-go-to-js-transpiler.md](08-go-to-js-transpiler.md)

## Stage 4 — Mobile codegen

- **Reactive core:** `<script type="go">` compiles into a shared Go mobile runtime library (`libgtxcore.so` via the Android NDK, `GtxCore.xcframework` via the Apple C ABI) running signals, `computed()`, `resource()`, `createForm()` and `router.Define` natively. How `<script type="ts">` components run on mobile is open ([17-backend-boundary.md](17-backend-boundary.md), item 13).
- **Native view tree:** `@garmi/ui` primitives and `@for (...; track ...)` blocks compile to Android (`android.view.View` / Jetpack Compose) and iOS (`UIView` / SwiftUI host) nodes driven by fine-grained signal subscriptions — individual text and style properties update without full-screen re-renders.
- **Native styles:** see [06-styles.md](06-styles.md#mobile-style-compilation).
- **Android (`--platform=android`):** JNI/NDK bridge and Gradle project in `.gtx/mobile/android/`; signed `.apk` (dev/QA) or `.aab` (store release).
- **iOS (`--platform=ios`):** `GtxCore.xcframework` and Swift/Obj-C host glue in `.gtx/mobile/ios/`; `.app` simulator bundles or signed `.ipa` archives.

## Stage 5 — esbuild bundling

- Entry points:
  - `spa`: the entry bundle (`app-<hash>.js`) plus a lazy chunk per `router.Get(...)` route and per `@defer` block
  - `mvc`: `gtx-runtime-<hash>.js`, one entry chunk per `client:*` island (`island-<Component>-<hash>.js`), and lazy `@defer` chunks
- `.gtx` loader plugin
- Scoped CSS: rewrite selectors, `:host` and `:deep(...)` with `data-gtx-<hash>`; output deduplicated per-route `.css` bundles
- Hashed output naming
- Source maps

## Stage 6 — Packaging

- `api`: Go binary + `openapi.json` + typed SDKs
- `spa`: static `dist/` (`--no-ssr`) OR Go binary with `//go:embed`
- `mvc`: single Go binary with `//go:embed`
- `mobile`: signed APK / AAB and IPA / XCFramework

## Asset manifest

Generated at `.gtx/gen/manifest.go` for `mvc`. It maps every route and component to its hashed JS chunks, preload hints and stylesheets:

```go
var Assets = map[string]Asset{
  "app.js":  { Path: ".gtx/dist/app-a1b2c3.js",  Size: 45120, Hash: "sha256:..." },
  "app.css": { Path: ".gtx/dist/app-a1b2c3.css", Size: 8192,  Hash: "sha256:..." },
  "routes":  { ... },
  "islands": { ... },
}
```

Embedded with `.gtx/dist` via `//go:embed` into the final binary.
