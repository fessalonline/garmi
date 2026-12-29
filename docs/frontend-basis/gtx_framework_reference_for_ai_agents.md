# GTX Full-Stack & Native Mobile Framework (`llms.txt`)

> A single-binary, pure-Go full-stack web + native mobile (Android & iOS) framework built around `.gtx` Single-File Components, TypeScript 7.1 (`typescript-go`), and Go `esbuild`. Designed for speed, enterprise modularity, low learning curve, and deterministic AI/human code generation across four selectable modes: **REST API (`api`)**, **Frontend SPA (`spa`)**, **Full-Stack MVC/SSR (`mvc`)**, and **Native Mobile (`mobile`)**.

---

## 1. Golden Rules (Mandatory Invariants)

1. **Zero `class` and Zero Component `struct`:**
   - **NEVER** declare `class` in `<script type="ts">` / `<script type="typescript">`.
   - **NEVER** declare component `struct` types containing `gtx.Signal`, `gtx.Input`, `gtx.Output`, or `gtx.Computed` fields in `<script type="go">` / `<script type="golang">`. (Plain data-model helper structs like `type UserItem struct { ... }` are permitted and hoisted automatically.)
   - Always use flat, top-level declarations: `const`/`let`/`function` in TypeScript, and `var`/`func` in Go.
2. **Zero Instance Receivers:**
   - **NEVER** use `this.` in TypeScript.
   - **NEVER** use method receivers `(c *Comp)` in Go `<script>`.
   - Top-level variables and functions reference one another directly by lexical name.
3. **Explicit `()` Getters in `<template>`:**
   - Every reactive primitive (`signal`, `input`, `computed`, `resource`, `param`, `query`) and zero-argument function **MUST** be invoked with `()` in `<template>` (`{{ count() }}`, `@if (isOpen())`, `[disabled]="form.submitting()"`).
   - Omitting `()` is a compile-time error (`GTX104`), except when binding two-way state via `[(prop)]="sig"`.
4. **Method Mutations & Event Emissions:**
   - Read state with `sig()`.
   - Mutate state with `sig.set(val)` / `sig.Set(val)` or `sig.update(fn)` / `sig.Update(fn)`.
   - Emit events with `out.emit(val)` / `out.Emit(val)`.
5. **Exact Identifier Casing:**
   - `<template>` expressions must match the exact identifier casing declared in `<script>` (`var count = gtx.Signal(0)` $\rightarrow$ `{{ count() }}`).
6. **Go Init Hook Naming:**
   - Use `func initComponent()` in Go `<script>`—**NEVER** `func init()`, which collides with Go's package-level `init()`.

---

## 2. Project Structure & Selectable Modes

### Directory Conventions
```text
├── components/                    # Auto-registered UI components (<Tab>, <UserCard>)
│   └── ui/
│       ├── tab-button.gtx         # Universal default
│       ├── tab-button.web.gtx     # Optional Web override (spa / mvc)
│       ├── tab-button.android.gtx # Optional Android override (mobile)
│       └── tab-button.ios.gtx     # Optional iOS override (mobile)
├── pages/                         # Route-bound pages, layouts & error boundaries
│   ├── root-layout.gtx
│   ├── root-error-page.gtx
│   └── home-page.gtx
├── packages/
│   └── <feature>/                 # Composable enterprise domain module
│       ├── pages/                 # Feature-scoped .gtx pages & layouts
│       ├── handlers.go            # Typed JSON/REST API endpoints
│       └── routes.go              # Exported router.Node sub-trees
└── apps/
    └── <app>/                     # Deployable application target
        ├── main.go                # Entrypoint (for api / mvc)
        └── routes.go              # App root route tree (var AppRoutes = router.Define(...))
```

### Automatic Component Tag Resolution
- Files inside `components/**/*.gtx` automatically resolve from **kebab-case** filenames to **PascalCase** tags without manual registration:
  - `components/tab.gtx` $\rightarrow$ `<Tab>`
  - `components/tab-panel.gtx` $\rightarrow$ `<TabPanel>`
  - `components/ui/user-profile-card.gtx` $\rightarrow$ `<UserProfileCard>`
- Platform overrides (`.web.gtx`, `.android.gtx`, `.ios.gtx`) automatically take precedence over `.gtx` when compiling for that target platform.
- Files inside `pages/` are **not** auto-registered as global tags; they are mounted explicitly in `routes.go`.

### CLI Commands & Application Modes
- `gtx new <name> --mode=api|spa|mvc|mobile|fullstack`
- `gtx dev --app=<name>`
- `gtx build --app=<name> --mode=api|spa|mvc|mobile [--platform=android|ios]`
- `gtx check`
- `gtx lsp`

| Mode | Runtime & Output Artifacts | Target Use Case |
| :--- | :--- | :--- |
| `api` | Standalone Go HTTP/JSON binary + OpenAPI 3.1 + generated Go/TS client SDKs | REST/RPC backend services & microservices |
| `spa` | Static `index.html` + TypeScript 7.1 $\rightarrow$ `esbuild` ESM chunks & scoped CSS | Client-rendered Single-Page Applications |
| `mvc` | Single Go SSR binary (`//go:embed` assets) + progressive forms + `client:*` islands | SEO/SSR web apps, dashboards, full-stack MVC |
| `mobile` | Native Android (`.apk`/`.aab`) & iOS (`.ipa`/`.xcframework`) via Go reactive core + native UI bindings | Cross-platform Android & iOS apps |

---

## 3. `.gtx` Single-File Component Anatomy

Every `.gtx` file has up to three root blocks:

```html
<script type="typescript | ts | go | golang">
  // Flat top-level reactive state, inputs, outputs, context, lifecycle & functions
</script>

<template>
  <!-- Declarative markup, bindings, control flow & <yield /> slots -->
</template>

<style type="css | scss | less" global?>
  /* Scoped by default (data-gtx-<hash> on Web; native layout styles on Mobile) */
</style>
```

### Reactivity, Inputs, Outputs & Context Primitives

| Primitive | TypeScript (`@framework/core`) | Go (`framework/gtx`) | Description |
| :--- | :--- | :--- | :--- |
| **Optional Input** | `const x = input<T>(def)` | `var x = gtx.Input[T](def)` | Prop passed from parent `[x]="expr"` |
| **Required Input** | `const x = input.required<T>()` | `var x = gtx.InputRequired[T]()` | Compile error (`GTX107`) if omitted |
| **Signal** | `const s = signal<T>(init)` | `var s = gtx.Signal[T](init)` | Local mutable reactive state |
| **Computed** | `const c = computed(() => ...)` | `var c = gtx.Computed(func() T { ... })` | Memoized derived read-only signal |
| **Effect** | `effect(() => { ... })` | `gtx.Effect(func() { ... })` | Side effect re-run when tracked signals change |
| **Output** | `const ev = output<T>()` | `var ev = gtx.Output[T]()` | Typed child-to-parent event `(ev)="fn($event)"` |
| **Resource** | `const r = resource(src, fn)` | `var r = gtx.Resource(src, fn)` | Signal-driven async loader (`.value()`, `.loading()`, `.error()`, `.reload()`) |
| **Context Key** | `createContext<T>('key')` | `gtx.CreateContext[T]("key")` | Typed dependency injection key across SSR/Client/Mobile |
| **Provide / Inject** | `provide(K, v)` / `inject(K)` | `gtx.Provide(K, v)` / `gtx.Inject(K)` | Shares reactive state down component subtrees |

### Lifecycle Hooks (Auto-Wired Top-Level Functions)
- **Before Initial Render (SSR, Web & Mobile):** `function init()` (TS) / `func initComponent()` (Go)
- **After Mount / Hydration (Web & Mobile):** `function mounted()` (TS) / `func mounted()` (Go)
- **On Unmount Cleanup (Web & Mobile):** `function destroy()` (TS) / `func destroy()` (Go)

---

## 4. Template Syntax, Control Flow & `<yield />` Rules

### 4.1 Bindings & Interpolation
- **Escaped Interpolation:** `{{ expression }}` (auto-XSS-escaped on Web).
- **Static Attribute:** `id="main"`
- **Property / Input Binding:** `[disabled]="isBusy()"` / `[user]="currentUser()"`
- **Class / Style / ARIA Binding:** `[class.active]="isActive()"` / `[style.color]="accent()"` / `[attr.aria-selected]="isActive()"`
- **Two-Way Binding:** `[(value)]="username"` (desugars to `[value]="username()"` + `(valueChange)="username.set($event)"`)
- **Event Binding & Modifiers:** `(click)="save($event)"`, `(keydown.enter)="submit()"`, `(submit.prevent)="onSubmit()"`, `(click.stop)="toggle()"`

### 4.2 Control Flow Directives
```html
<!-- Conditional -->
@if (status() === 'loading') {
  <Spinner />
} @else if (status() === 'error') {
  <ErrorBanner [message]="errorMsg()" />
} @else {
  <MainContent />
}

<!-- List Loop (track is MANDATORY; exposes $index and $count) -->
@for (item of items(); track item.id) {
  <li>{{ $index + 1 }}/{{ $count }}: {{ item.name }}</li>
} @empty {
  <li>No records found.</li>
}

<!-- Pattern Matching -->
@switch (role()) {
  @case ('admin') { <AdminBadge /> }
  @case ('editor') { <EditorBadge /> }
  @default { <ViewerBadge /> }
}

<!-- Lazy Code-Splitting (triggers: viewport, interaction, idle, hover, timer(500ms), when cond()) -->
@defer (on viewport; prefetch on idle) {
  <HeavyChart [data]="series()" />
} @placeholder (minimum 200ms) {
  <div class="skeleton">Loading chart...</div>
} @loading (after 100ms; minimum 300ms) {
  <Spinner />
} @error {
  <p>Chart failed to load.</p>
}
```

### 4.3 Deterministic `<yield />` Slot Rules (`GTX105`)
1. **0 `<yield />` tags:** Closed component; passing children is a compile error.
2. **1 `<yield />` tag:** Accepts `0`, `1`, or `N` children and renders them sequentially.
3. **2+ `<yield />` tags (Sequential):** Accepts `0..N` children (where `N` = number of `<yield />` tags); trailing slots are optional; `> N` children is a compile error.
4. **Numbered Slots (`#1`, `#2`, ...):** Attach `#n` to `<yield #n />` or caller children (`<Nav #1 /><Logo #2 />`). **All-or-nothing rule:** if `#n` is used on one sibling, it is required on all siblings in that scope.
5. **Named Slots (`$"name"`):** Attach `$"header"` to `<yield $"header" />` and caller children (`<Nav $"header" />`). **All-or-nothing rule:** if `$"name"` is used on one tag, it is required on all siblings in that scope.
6. **Multi-Node Slot Grouping (`<group>`):** Wrap multiple elements inside `<group #1>...</group>` or `<group $"header">...</group>` to project multiple nodes into a single slot.

### 4.4 Cross-Platform UI Primitives (`@framework/ui`)
- **Web-Only (`spa` / `mvc`):** Use standard HTML (`<div>`, `<section>`, `<button>`, `<input>`, `<form>`) or `@framework/ui`.
- **Cross-Platform (`mobile` + Web):** Use `@framework/ui` primitives (`<View>`, `<Text>`, `<Button>`, `<TextInput>`, `<ScrollView>`, `<Image>`)—using raw HTML tags in `--mode=mobile` without a `.android.gtx`/`.ios.gtx` override triggers `GTX108`.

---

## 5. SSR Island Hydration & Forms

### Island Hydration Directives (`--mode=mvc`)
- *(default)*: Static SSR HTML; hydrates immediately if component defines `<script type="ts">`.
- `client:idle`: Hydrates via `requestIdleCallback`.
- `client:visible`: Hydrates via `IntersectionObserver`.
- `client:interaction`: Hydrates on first pointer, focus, or keyboard event.
- `client:only`: Skips SSR; renders strictly on client.
- `server:only`: Renders strictly on Go server; zero client JS shipped.
- SSR state serializes into `<script type="application/gtx-state" data-gtx-id="...">` for zero-refetch hydration.

### Signal-Backed Forms (`@framework/forms`)
```html
<script type="typescript">
import { createForm, validators } from '@framework/forms';

const loginForm = createForm({
  email: ['', [validators.required(), validators.email()]],
  password: ['', [validators.required(), validators.minLength(8)]],
});

async function handleSubmit() {
  if (!loginForm.valid()) { loginForm.markAllTouched(); return; }
  await loginForm.submit(async (values) => { /* POST values */ });
}
</script>

<template>
  <form [form]="loginForm" (submit.prevent)="handleSubmit()">
    <input type="email" [field]="loginForm.email" />
    @if (loginForm.email.touched() && loginForm.email.errors()) {
      <span>{{ loginForm.email.errors()[0].message }}</span>
    }
    <button type="submit" [disabled]="loginForm.submitting()">Sign In</button>
  </form>
</template>
```
- Supports `createFieldArray()` (`.push()`, `.remove(i)`, `.move(from, to)`), automatic CSS classes (`.gtx-valid`, `.gtx-invalid`, `.gtx-touched`, `.gtx-dirty`, `.gtx-pending`), `aria-invalid`, and native `method="POST"` progressive enhancement when paired with a Go `action` handler.

---

## 6. Explicit Go Routing (`routes.go`), Loaders, Actions & REST APIs

### Composable Feature Routes (`packages/users/routes.go`)
```go
package users

import (
	"app/packages/users/pages"
	"framework/gtx/router"
)

func Routes() router.Node {
	return router.Group("/users",
		router.Layout(pages.UserLayout,
			router.ErrorBoundary(pages.UserErrorPage),
			router.Get("/", pages.UserListPage),
			router.Get("/:id", pages.UserDetailPage),
			router.Post("/:id", pages.UserDetailPage.Action),
			router.Post("/:id/email", pages.UserDetailPage.Action("updateEmail")),
		),
	)
}

func APIRoutes() router.Node {
	return router.Group("/users",
		router.Api("GET", "/", ListUsersJSON),
		router.Api("POST", "/", CreateUserJSON),
		router.Api("GET", "/:id", GetUserJSON),
	)
}
```

### App Root Routes (`apps/web/routes.go`)
```go
package main

import (
	"app/middleware"
	"app/packages/users"
	"app/pages"
	"framework/gtx/router"
)

var AppRoutes = router.Define(
	router.Layout(pages.RootLayout,
		router.ErrorBoundary(pages.RootErrorPage),
		router.Get("/", pages.HomePage),
		router.Get("/pricing", pages.PricingPage, router.WithConfig(router.Config{
			RenderMode: router.Prerender, // SSR | Prerender | HybridISR
		})),
		router.Group("/app",
			router.Use(middleware.RequireAuth),
			router.Mount(users.Routes()),
		),
	),
	router.Group("/api/v1",
		router.Use(middleware.RateLimit),
		router.Mount(users.APIRoutes()),
	),
)
```

### Route Primitives, Loaders & Actions
- **Path Patterns:** Static (`/about`), Named Param (`/users/:id`), Optional (`/blog/:page?`), Wildcard (`/docs/*slug`).
- **Mobile Navigators:** `router.MobileStack(...)` and `router.MobileTabs(...)` (automatically degrade to standard layouts on Web).
- **Route Signals:**
  - Go: `router.Param[string]("id")`, `router.Query[string]("tab", "overview")`, `router.URL()`, `router.Error()`
  - TS: `param<string>('id')`, `query<string>('tab', 'overview')`, `routeUrl()`
- **Navigation:** `<Link href="/app/users/1" prefetch="hover" activeClass="active">`, `navigate('/path', { replace: true })`, `onBeforeNavigate((to, from, cancel) => ...)`.
- **Page Loader (`mvc`/`spa`/`mobile`):** `func load(ctx *router.Context) error` runs concurrently across matched layouts and pages before rendering.
- **Form Actions (`mvc`):** `func action(ctx *router.Context) error` (default `POST`) or `func actionUpdateEmail(ctx *router.Context) error` (named action).
- **REST Endpoints (`api`/`mvc`):** `func CreateUserJSON(ctx *router.Context, body CreateUserInput) error` validates struct tags (`validate:"required,email"`), emits OpenAPI 3.1, and generates typed Go & TS client SDKs.

---

## 7. Complete Harmonized Component Example

```html
<!-- components/counter-card.gtx (Cross-Platform Web + Mobile) -->
<script type="typescript">
import { input, signal, computed, output } from '@framework/core';

const title = input.required<string>();
const step = input<number>(1);
const count = signal<number>(0);
const doubled = computed(() => count() * 2);
const changed = output<number>();

function increment() {
  count.update(n => n + step());
  changed.emit(count());
}
</script>

<template>
  <View class="card">
    <Text class="heading">{{ title() }}</Text>
    <Text>Count: {{ count() }} | Doubled: {{ doubled() }}</Text>
    <Button (press)="increment()" (click)="increment()">
      <Text>+{{ step() }}</Text>
    </Button>
    <yield />
  </View>
</template>

<style type="css">
.card { padding: 16px; border-radius: 8px; border: 1px solid #e2e8f0; }
.heading { font-weight: 700; font-size: 18px; }
</style>
```

---

## 8. Compiler Error Code Reference (`gtx check`)
- `GTX001`: Duplicate component tag name resolved in `components/`.
- `GTX101`: Forbidden `class` declaration in `<script type="ts">`.
- `GTX102`: Forbidden component `struct` with reactive fields in `<script type="go">`.
- `GTX103`: Forbidden `this.` or Go method receiver `(c *T)` in `<script>`.
- `GTX104`: Missing `()` invocation on reactive identifier in `<template>`.
- `GTX105`: Invalid `<yield />` child count or mixed numbered/named slot positioning.
- `GTX106`: Missing `track` expression on `@for` directive.
- `GTX107`: Missing required `input.required` / `gtx.InputRequired` prop on component call site.
- `GTX108`: Web-only HTML tag used in `--mode=mobile` without `.android.gtx`/`.ios.gtx` override.