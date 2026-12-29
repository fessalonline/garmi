# `.gtx` Pure-Go Compiler & Bundler Specification

## 1. Overview & Multi-Target Toolchain Architecture

The `gtx` compiler (`gtx new`, `gtx build`, `gtx dev`, `gtx check`, `gtx lsp`) is a **single, self-contained Go binary** with zero Node.js runtime dependencies. From one codebase and one `.gtx` syntax, it compiles optimized outputs for **four selectable application modes**:

1. **`--mode=api` (REST / RPC API):** Compiles `apps/<app>/routes.go` and `router.Api` handlers into a standalone Go HTTP/JSON binary, an OpenAPI 3.1 spec, and typed client SDKs.
2. **`--mode=spa` (Frontend SPA):** Compiles `.gtx` components (`<script type="ts">`) via **TypeScript 7.1 (`typescript-go`)** and bundles static assets via the **Go `esbuild` library**.
3. **`--mode=mvc` (Full-Stack MVC / SSR):** Compiles Go SSR component structs/writers alongside TypeScript 7.1 + `esbuild` interactive islands into a single embedded Go executable.
4. **`--mode=mobile` (Native Android & iOS):** Compiles `.gtx` components (resolving `.android.gtx` / `.ios.gtx` overrides) into native Android (`.apk` / `.aab`) and iOS (`.ipa` / `.xcframework`) binaries powered by a Go reactive runtime core and native platform UI trees.

### End-to-End Multi-Target Pipeline

```text
  [.gtx Source Files]  +  [apps/<app>/routes.go & packages/<feature>/routes.go]
           │
           ▼
  ┌─────────────────────────────────────────────────────────────────────┐
  │ Stage 1: Discovery, Platform Resolution & Structural Validator (Go) │
  │  • Scans components/**/*.gtx (resolving .web / .android / .ios)     │
  │  • Enforces no class/struct, () getter syntax, & <yield /> arity   │
  └────────┬───────────────────────┬──────────────────────────┬─────────┘
           │ (--mode=api / mvc)    │ (--mode=spa / mvc)       │ (--mode=mobile)
           ▼                       ▼                          ▼
  ┌──────────────────┐   ┌──────────────────────────┐   ┌────────────────────────┐
  │ Stage 2: Go SSR  │   │ Stage 3: TypeScript 7.1  │   │ Stage 4: Mobile Native │
  │ & API Codegen    │   │ (`typescript-go`)        │   │ Codegen (Android/iOS)  │
  │ • var -> struct  │   │ • Virtual FS & Content   │   │ • Go C-ABI/gomobile    │
  │ • Streaming HTML │   │   Mappers -> .gtx errors │   │   reactive core        │
  │ • OpenAPI + SDKs │   │ • Emits ES2026 JS        │   │ • Native View/Layout   │
  └────────┬─────────┘   └────────────┬─────────────┘   │   bindings + Gradle/   │
           │                          │                 │   Xcode packaging      │
           │                          ▼                 └───────────┬────────────┘
           │             ┌──────────────────────────┐               │
           │             │ Stage 5: Go `esbuild`    │               │
           │             │ • Island & @defer chunks │               │
           │             │ • Scoped CSS (`data-gtx`)│               │
           │             └────────────┬─────────────┘               │
           ▼                          ▼                             ▼
  ┌─────────────────────────────────────────────────────────────────────┐
  │ Stage 6: Target Artifact Packaging                                  │
  │  • api: Standalone Go API binary + openapi.json + typed client SDK  │
  │  • spa: Static dist/ bundle (index.html + hashed JS/CSS chunks)     │
  │  • mvc: Single Go SSR binary with //go:embed assets & manifest      │
  │  • mobile: Signed Android APK/AAB & iOS IPA / XCFramework           │
  └─────────────────────────────────────────────────────────────────────┘
```

---

## 2. Stage 1: Discovery, Platform Resolution & Structural Validation

### 2.1 File Discovery & Platform-Specific Tag Resolution
The compiler resolves project files according to `routing-spec.md` and the active target platform (`web`, `android`, or `ios`):
* **`components/**/*.gtx`:** Scanned recursively and mapped from `kebab-case` to `PascalCase` tags (`tab-button.gtx` $\rightarrow$ `<TabButton>`).
* **Platform Override Precedence:** When compiling for a target platform, `<name>.<platform>.gtx` (e.g., `tab-button.ios.gtx` when building iOS, or `tab-button.web.gtx` when building `spa`/`mvc`) takes precedence over the generic `<name>.gtx`. Duplicate tags at the same precedence level emit `GTX001: Duplicate component tag`.
* **`pages/**/*.gtx` & `packages/<feature>/pages/*.gtx`:** Compiled into typed page descriptors (`pages.HomePage`, `userspages.UserDetailPage`) and validated against route bindings in `routes.go`.

### 2.2 SFC Block Extraction & AST
A streaming custom-block parser splits each `.gtx` file into three AST nodes while preserving exact byte offsets (`StartOffset`, `EndOffset`, `Line`, `Col`):
1. `ScriptBlock` (`lang`: `"ts"` | `"go"`, `rawCode`: `string`, `offset`: `Span`)
2. `TemplateBlock` (`nodes`: `[]TemplateNode`, `offset`: `Span`)
3. `StyleBlock` (`lang`: `"css"` | `"scss"` | `"less"`, `global`: `bool`, `rawCSS`: `string`, `offset`: `Span`)

### 2.3 Compile-Time Structural Invariants

| Error Code | Rule Enforced | Validation Check |
| :--- | :--- | :--- |
| `GTX101` | No `class` in TS | AST check via TypeScript 7.1 parser rejects `ClassDeclaration` / `ClassExpression` inside `<script type="ts">`. |
| `GTX102` | No component `struct` in Go | AST check via `go/parser` rejects `struct` types containing `gtx.Signal`, `gtx.Input`, `gtx.Output`, or `gtx.Computed` fields. |
| `GTX103` | No receivers (`this.` / `(c *T)`) | Rejects `ThisKeyword` in TS and `FuncDecl.Recv != nil` in Go `<script>`. |
| `GTX104` | Mandatory `()` invocation | Verifies every reactive identifier (`signal`, `input`, `computed`, `resource`, `param`, `query`) referenced in `<template>` is followed by `()` unless passed to `[(prop)]="sig"`. |
| `GTX105` | `<yield />` arity & positioning | Enforces `0`, `1`, or `N` child count limits, plus all-or-nothing rules for `#n` numbered and `$"name"` named slots. |
| `GTX106` | Mandatory `@for` `track` | Rejects `@for` blocks missing a `track` expression. |
| `GTX107` | Required `input.required` | Verifies every parent call site `<Comp ... />` supplies all `input.required<T>()` / `gtx.InputRequired[T]()` props. |
| `GTX108` | Mobile primitive compatibility | In `--mode=mobile`, rejects raw web-only HTML tags (`<div>`, `<span>`, `<form>`) unless a `.android.gtx`/`.ios.gtx` override is provided or `@framework/ui` primitives (`<View>`, `<Text>`) are used. |

---

## 3. Stage 2: Go SSR & REST API Code Generation (`--mode=mvc` & `--mode=api`)

### 3.1 REST API & Typed SDK Generation (`--mode=api` & `router.Api`)
When `apps/<app>/routes.go` registers `router.Api(...)` handlers:
1. **Zero-Reflection Request Binding:** Inspects the handler's typed Go input struct (`CreateUserInput`) via `go/types` and emits direct JSON decoder + struct tag validation code (`validate:"required,email"`).
2. **OpenAPI 3.1 & Client SDK Emission:** Generates `openapi.json` alongside typed Go (`packages/sdk/client.go`) and TypeScript (`@app/sdk/client.ts`) API clients so `spa`, `mvc`, and `mobile` apps call backend endpoints with full end-to-end type safety.

### 3.2 Top-Level `var` & `func` Lifting (`--mode=mvc`)
For every `.gtx` file used in `mvc` mode, the compiler rewrites flat top-level declarations into a thread-safe per-instance Go `struct` (`<name>.gtx.go`):

```go
// Generated Go (tabs.gtx.go)
package components

import "framework/gtx"

type TabsInstance struct {
	defaultTab gtx.InputSignal[string]
	active     gtx.SignalState[string]
	tabChanged gtx.OutputEmitter[string]
	ctx        *gtx.RenderContext
}

func NewTabsInstance(ctx *gtx.RenderContext) *TabsInstance {
	return &TabsInstance{
		defaultTab: gtx.NewInput[string](""),
		active:     gtx.NewSignal[string](""),
		tabChanged: gtx.NewOutput[string](),
		ctx:        ctx,
	}
}

func (c *TabsInstance) initComponent() {
	c.active.Set(c.defaultTab())
}
```

* **Streaming HTML & State Serialization:** `<template>` nodes compile into buffered `io.Writer` string writes (`ctx.WriteString(...)`) with `html.EscapeString` on `{{ expr }}`. Components with `client:*` emit `<gtx-island ...>` wrappers and `<script type="application/gtx-state">` JSON payloads.

---

## 4. Stage 3: TypeScript 7.1 (`typescript-go`) Compilation (`--mode=spa` & `--mode=mvc`)

All TypeScript parsing, type-checking, template expression verification, and `.ts` $\rightarrow$ `.js` transpilation executes natively in Go using **TypeScript 7.1 (`typescript-go`)**.

### 4.1 In-Memory Virtual Filesystem (`typescript/fs`)
The compiler mounts an in-memory virtual filesystem snapshot (`createFileSystemFromSnapshot`) containing:
1. Real project `.ts` files (`shared/tabs-context.ts`, `@framework/core`, `@framework/router`, `@framework/ui`, and generated `@app/sdk`).
2. Virtual `.ts` files synthesized from `.gtx` components:
   * `.gtx/virtual/components/tab-button.gtx.ts` (component logic + typed template checker)
   * `.gtx/virtual/components/tab-button.gtx.d.ts` (public prop/event interface for cross-component type-checking)

### 4.2 Synthesized Template Type-Checking & Content Mappers
* **Template Verification:** Appends a stripped `__gtxTemplateCheck()` function to each virtual `.ts` file so every `[prop]`, `(event)`, `@if`, and `{{ expr }}` expression is statically verified by TypeScript 7.1.
* **Exact `.gtx` Diagnostics via Content Mappers:** Registers a **TypeScript 7.1 Content Mapper** (`ContentMapper`) for every virtual `.gtx.ts` file, mapping virtual `.ts` offsets back to exact line/column spans inside `<template>` or `<script>` of the source `.gtx` file for CLI errors and `gtx lsp`.
* **ES2026 Emission:** Emits clean ESM `.js` modules in memory for `esbuild`.

---

## 5. Stage 4: Native Mobile Compilation (`--mode=mobile` — Android & iOS)

When building with `--mode=mobile`, the compiler targets **Android** and **iOS** without requiring developers to rewrite state management, forms, context, or routing:

### 5.1 Shared Go Reactive Core + Native Platform UI Bridges
1. **Reactive Logic Compilation:**
   * `<script type="go">` compiles directly into a shared Go mobile runtime library (`libgtxcore.so` via Android NDK / `GtxCore.xcframework` via Apple C-ABI), running signals, `computed()`, `resource()`, `createForm()`, and `router.Define` at native Go speed.
   * `<script type="ts">` components are either compiled via Go-embedded QuickJS/JSC bindings or auto-transpiled to Go reactive graphs when pure signal primitives are used.
2. **Declarative Template $\rightarrow$ Native View Tree:**
   * `@framework/ui` primitives (`<View>`, `<Text>`, `<Button>`, `<TextInput>`, `<ScrollView>`, `<Image>`) and `@for (...; track ...)` blocks compile into native Android (`android.view.View` / Jetpack Compose nodes) and iOS (`UIView` / SwiftUI host nodes) driven by fine-grained signal subscriptions (updating individual text/style properties directly without full-screen re-renders).
   * Platform-specific `.android.gtx` and `.ios.gtx` files bind directly to native platform APIs (biometrics, camera, push notifications, haptics).
3. **Native Style Compilation:** `<style>` blocks compile flexbox, padding, margin, typography, border-radius, and color tokens into native layout attributes (`Yoga` / native constraint properties).

### 5.2 Mobile Packaging Outputs
* **Android (`--platform=android`):** Generates the JNI/NDK bridge, Gradle wrapper project in `.gtx/mobile/android/`, and builds signed `.apk` (dev/QA) or `.aab` (Play Store release) bundles.
* **iOS (`--platform=ios`):** Generates `GtxCore.xcframework`, Swift/Obj-C host glue in `.gtx/mobile/ios/`, and builds `.app` simulator bundles or signed `.ipa` archives.

---

## 6. Stage 5: Go `esbuild` Bundling & Scoped CSS (`--mode=spa` & `--mode=mvc`)

For Web targets (`spa` and `mvc`), transpiled JavaScript modules and component styles are bundled via `esbuild`'s native Go API (`github.com/evanw/esbuild/pkg/api`):

* **Entry Points:**
  * In `--mode=spa`: Generates the SPA entry bundle (`app-<hash>.js`) plus lazy route chunks for every `router.Get(...)` in `routes.go` and every `@defer` block.
  * In `--mode=mvc`: Generates `gtx-runtime-<hash>.js`, one isolated entry chunk per `client:*` island (`island-<Component>-<hash>.js`), and lazy `@defer` chunks.
* **Scoped CSS (`data-gtx-<hash>`):** Compiles SCSS/Less to CSS, rewrites `:host` and `:deep(...)` selectors with component scope attributes, and outputs deduplicated per-route `.css` bundles.

---

## 7. Stage 6: Asset Manifest, Incremental Dev & Unified LSP

### 7.1 Generated Asset Manifest (`.gtx/gen/manifest.go` for `mvc`)
Maps every route and component to its hashed JS chunks, preload hints, and CSS stylesheets, embedding `.gtx/dist/assets` via `//go:embed` into a single zero-dependency Go binary.

### 7.2 CLI Developer Experience (`gtx` Binary)

| Command | Behavior |
| :--- | :--- |
| `gtx new <name> --mode=api\|spa\|mvc\|mobile\|fullstack` | Scaffolds a tailored project or enterprise monorepo pre-configured for the chosen target mode(s). |
| `gtx dev --app=<name>` | Runs incremental in-memory TypeScript 7.1 snapshots, `esbuild` rebuilds, Go server hot-restart (for `api`/`mvc`), or Android/iOS emulator live-reload (for `mobile`). |
| `gtx build --app=<name> --mode=<mode>` | Produces the production artifact (Go API binary, static SPA dist, embedded MVC binary, or Android/iOS package). |
| `gtx check` | Runs structural validation (`GTX001`–`GTX108`), Go type-checking, and TypeScript 7.1 `<template>` verification across all apps. |
| `gtx lsp` | Unified Language Server combining `gopls` and TypeScript 7.1 Content Mappers for `.gtx` diagnostics, hover types, and completions across Web, API, and Mobile. |