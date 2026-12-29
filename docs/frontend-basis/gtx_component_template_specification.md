# `.gtx` Component & Template Specification

## 1. Overview & Multi-Target Philosophy

A `.gtx` file encapsulates a single, self-contained UI component combining component logic (`<script>`), declarative markup (`<template>`), and scoped styles (`<style>`).

Designed for **mid-level to enterprise applications** and **zero-friction AI/human learning**, `.gtx` enforces one unified mental model across four selectable application modes:
1. **REST / RPC API (`--mode=api`):** Pure Go HTTP/JSON/OpenAPI backend services.
2. **Frontend SPA (`--mode=spa`):** Client-rendered TypeScript signal applications bundled with `esbuild`.
3. **Full-Stack MVC / SSR (`--mode=mvc`):** Go server-rendered templates with progressive forms and selective `client:*` island hydration.
4. **Native Mobile (`--mode=mobile`):** Native Android and iOS applications sharing the exact same reactive signals, forms, context, and `.gtx` syntax.

### Automatic Component Tag Resolution & Platform Overrides
The compiler automatically maps `.gtx` filenames inside `components/` from **kebab-case** to **PascalCase** custom tags without manual registration:

| File Path | Resolved Component Tag | Target Scope |
| :--- | :--- | :--- |
| `components/tab.gtx` | `<Tab>` | Default across all platforms |
| `components/tab-panel.gtx` | `<TabPanel>` | Default across all platforms |
| `components/tab-button.web.gtx` | `<TabButton>` | Overrides `<TabButton>` on Web (`spa` / `mvc`) |
| `components/tab-button.android.gtx` | `<TabButton>` | Overrides `<TabButton>` on Android (`mobile`) |
| `components/tab-button.ios.gtx` | `<TabButton>` | Overrides `<TabButton>` on iOS (`mobile`) |

---

## 2. Top-Level File Structure

Every `.gtx` file consists of up to three root blocks:

```html
<script type="typescript | ts | go | golang">
  // Component state, inputs, outputs, signals, context, and functions
</script>

<template>
  <!-- Declarative markup, control flow, bindings, and <yield /> slots -->
</template>

<style type="css | scss | less" global?>
  /* Component-scoped or global styles (mapped to CSS on Web, layout/style props on Mobile) */
</style>
```

---

## 3. Harmonized `<script>` Architecture (No `class`, No `struct`)

To maintain a 1:1 mental model across frontend TypeScript, backend Go, and mobile targets, **neither `class` (in TypeScript) nor component `struct` definitions (in Go) are permitted**. All targets use flat, top-level declarations with direct lexical access.

### Universal `<script>` Rules
1. **No Instance Receivers:** `this.` is forbidden in TypeScript, and explicit method receivers `(c *Component)` are forbidden in Go. Top-level variables and functions reference one another directly by name.
2. **Explicit Top-Level Declarations:**
   * **TypeScript:** Use standard `const` / `let` and `function`.
   * **Go:** Use standard `var` and `func` (the compiler automatically lifts top-level `var` bindings into a thread-safe, per-instance Go `struct` and binds top-level `func` declarations as methods on that struct).
3. **Helper Data Types in Go:** While component structs are forbidden, local data-shape structs (`type TabItem struct { ... }`) are allowed and automatically hoisted to package scope by the compiler.
4. **Universal Getter/Mutator Rule:**
   * **Reading reactive values** always uses function invocation: `count()`, `id()`, `isActive()`, `field.value()`.
   * **Mutating state or emitting events** always uses methods: `count.set(1)` / `count.Set(1)`, `onSelect.emit(v)` / `onSelect.Emit(v)`.
5. **Template Identifier Casing:** `<template>` expressions reference `<script>` identifiers using the exact casing declared in `<script>` (e.g., `var count = gtx.Signal(0)` is called as `{{ count() }}` in `<template>`).

### TypeScript Target (`type="typescript"` or `type="ts"`)
```html
<script type="typescript">
import { signal, computed, input, output } from '@framework/core';

const step = input<number>(1);
const count = signal<number>(0);
const doubled = computed(() => count() * 2);
const changed = output<number>();

function increment() {
  count.update(n => n + step());
  changed.emit(count());
}
</script>
```

### Go Target (`type="go"` or `type="golang"`)
```html
<script type="go">
import "framework/gtx"

var step = gtx.Input[int](1)
var count = gtx.Signal[int](0)
var doubled = gtx.Computed(func() int { return count() * 2 })
var changed = gtx.Output[int]()

func increment() {
  count.Update(func(n int) int { return n + step() })
  changed.Emit(count())
}
</script>
```

---

## 4. Reactivity, Inputs, Outputs & Context Primitives

| Primitive | TypeScript Syntax | Go Syntax | Purpose |
| :--- | :--- | :--- | :--- |
| **Optional Input** | `const x = input<T>(defaultVal)` | `var x = gtx.Input[T](defaultVal)` | Receives prop from parent (`[x]="..."`) |
| **Required Input** | `const x = input.required<T>()` | `var x = gtx.InputRequired[T]()` | Compile-time error if omitted by parent |
| **Signal** | `const s = signal<T>(init)` | `var s = gtx.Signal[T](init)` | Local mutable reactive state |
| **Computed** | `const c = computed(() => ...)` | `var c = gtx.Computed(func() T { ... })` | Memoized, read-only derived signal |
| **Effect** | `effect(() => { ... })` | `gtx.Effect(func() { ... })` | Runs side effects when tracked signals change |
| **Output** | `const ev = output<T>()` | `var ev = gtx.Output[T]()` | Emits typed events to parent `(ev)="..."` |
| **Resource** | `const r = resource(src, loader)` | `var r = gtx.Resource(src, loader)` | Signal-driven async data fetcher |

### Typed Keyed Context (`createContext` / `provide` / `inject`)
To support seamless state sharing across SSR (Go), Client Hydration (TypeScript), and Mobile screens, context uses explicit typed keys:

```typescript
// shared/tabs-context.ts
import { createContext, Signal } from '@framework/core';
export interface TabsContext { active: Signal<string>; select: (id: string) => void; }
export const TABS_CTX = createContext<TabsContext>('tabs');
```

```go
// shared/tabs_context.go
package shared
import "framework/gtx"
type TabsContext struct { Active gtx.Signal[string]; Select func(id string) }
var TabsCtx = gtx.CreateContext[TabsContext]("tabs")
```

* **Provider:** `provide(TABS_CTX, { active, select })` (TS) / `gtx.Provide(shared.TabsCtx, ...)` (Go)
* **Consumer:** `const ctx = inject(TABS_CTX)` (TS) / `var ctx = gtx.Inject(shared.TabsCtx)` (Go)

---

## 5. Component Lifecycle Hooks

Top-level lifecycle functions are automatically wired by the compiler without registration boilerplate:

| Hook Function | Execution Timing | Runtime Availability |
| :--- | :--- | :--- |
| `init()` / `func initComponent()` | Runs once after inputs are bound, before initial render | SSR (Go), Web Client (TS), & Mobile |
| `mounted()` / `func mounted()` | Runs once after DOM nodes or native views are mounted | Web Client (TS) & Mobile |
| `destroy()` / `func destroy()` | Runs on unmount to clean up timers, listeners, and effects | Web Client (TS) & Mobile |

*(Note: In Go, `initComponent()` is used instead of `init()` to avoid colliding with Go's package-level `func init()` reserved function.)*

---

## 6. `<template>` Syntax, Bindings & Cross-Platform Primitives

### 6.1 Text Interpolation & Expressions
* **HTML-Escaped Interpolation:** `{{ expression }}` automatically escapes output to prevent XSS on Web and renders text nodes on Mobile.
* **Explicit Invocation Rule:** Signals, inputs, computed values, and zero-argument functions **must always include `()`** in templates (`{{ count() }}`, `@if (isActive())`). Omitting `()` is a compile-time error.

### 6.2 Attribute, Property, Two-Way & Event Bindings

| Syntax | Direction | Behavior |
| :--- | :--- | :--- |
| `attr="literal"` | Static | Passes static string attribute |
| `[prop]="expr"` | Parent -> Child | Evaluates `expr` and binds typed value to input/DOM/native property |
| `[(prop)]="sig"` | Two-Way | Binds `[prop]="sig()"` and listens to `(propChange)="sig.set($event)"` |
| `(event)="handler($event)"` | Child -> Parent | Listens to DOM events, native gestures (`(press)`), or `output()` emitters |
| `(keydown.enter)="submit()"` | DOM Modifier | Supports `.enter`, `.escape`, `.prevent`, `.stop` |

### 6.3 Web HTML vs. Universal Cross-Platform Primitives (`@framework/ui`)
* **Web-Only Projects (`--mode=spa` or `--mode=mvc`):** Developers can use standard semantic HTML tags (`<div>`, `<button>`, `<input>`, `<section>`) directly.
* **Cross-Platform Web + Mobile Projects (`--mode=mobile` or shared UI packages):** Using `@framework/ui` primitives (`<View>`, `<Text>`, `<Button>`, `<TextInput>`, `<ScrollView>`, `<Image>`) compiles to semantic accessible HTML/CSS on Web and native Android/iOS views on Mobile from a single `.gtx` file.

---

## 7. Control Flow Directives

### 7.1 Conditional Rendering (`@if`)
```html
@if (status() === 'loading') {
  <Spinner />
} @else if (status() === 'error') {
  <ErrorBanner [message]="errorMessage()" />
} @else {
  <div class="content"><yield /></div>
}
```

### 7.2 List Rendering (`@for` with Mandatory `track`)
Every `@for` block requires a `track` expression for deterministic DOM/native list reconciliation and exposes `$index` and `$count`:
```html
@for (item of items(); track item.id) {
  <li>{{ $index + 1 }} of {{ $count }}: {{ item.label }}</li>
} @empty {
  <li class="empty">No items found.</li>
}
```

### 7.3 Pattern Matching (`@switch`)
```html
@switch (role()) {
  @case ('admin') { <AdminBadge /> }
  @case ('editor') { <EditorBadge /> }
  @default { <ViewerBadge /> }
}
```

---

## 8. Element Nesting & `<yield />` Rules

Components project nested caller content using `<yield />`:

1. **Zero `<yield />` tags:** Component is closed. Passing child elements throws a compile-time syntax error.
2. **One `<yield />` tag:** Accepts `0`, `1`, or `N` child elements/components and renders them sequentially in order.
3. **Two or more `<yield />` tags (Default Sequential):** Accepts `0` up to `N` children (where `N` is the number of `<yield />` tags). Trailing `<yield />` tags are optional. Passing more than `N` children throws a compile-time syntax error.
4. **Numbered Positioning (`#1`, `#2`, ...):**
   * Attach `#n` either to caller elements (`<Logo #2 /><Nav #1 />`) or to `<yield #n />` tags inside the component definition.
   * All-or-nothing rule: If `#n` is used on one sibling tag, it is required on all sibling tags in that scope.
5. **Named Positioning (`$"name"`):**
   * Attach `$"key"` to `<yield $"header" />` and matching caller children (`<Nav $"header" />`).
   * All-or-nothing rule: If `$"key"` is used on one tag, it is required on all sibling tags in that scope.
6. **Multi-Element Slot Grouping (`<yield-group>`):** Wrap multiple elements inside `<yield-group #1>...</yield-group>` or `<yield-group $"header">...</yield-group>` to project multiple nodes into a single multi-yield slot.

---

## 9. Async Data (`resource()`) & `@defer` Blocks

### 9.1 Signal-Driven Async Data (`resource()`)
`resource()` tracks reactive source signals, cancels in-flight requests when parameters change, and exposes `.value()`, `.loading()`, `.error()`, and `.reload()`:

```html
<script type="typescript">
import { signal, resource } from '@framework/core';

const userId = signal<string>('u_101');
const user = resource(
  () => userId(),
  async (id, { signal: abortSignal }) => {
    const res = await fetch(`/api/users/${id}`, { signal: abortSignal });
    return res.json();
  }
);
</script>

<template>
  @if (user.loading()) {
    <p>Loading profile...</p>
  } @else if (user.error()) {
    <button (click)="user.reload()">Retry</button>
  } @else {
    <h2>{{ user.value().name }}</h2>
  }
</template>
```

### 9.2 Lazy Code-Splitting (`@defer`)
`@defer` splits heavy subtrees into separate bundles (or deferred native view mounts on mobile) and renders them based on declarative triggers:

```html
@defer (on viewport; prefetch on idle) {
  <HeavyAnalyticsChart [data]="metrics()" />
} @placeholder (minimum 200ms) {
  <div class="chart-skeleton">Chart will load when visible</div>
} @loading (after 100ms; minimum 300ms) {
  <Spinner />
} @error {
  <p>Failed to load analytics module.</p>
}
```
* **Supported Triggers:** `on viewport`, `on interaction`, `on idle`, `on hover`, `on timer(500ms)`, `when condition()`.

---

## 10. Scoped `<style>` Encapsulation

By default, `<style>` blocks are automatically scoped to the declaring component:
* **Web (`spa` / `mvc`):** Scoped via compiler-generated `data-gtx-<hash>` attributes (`:host` and `:deep()` supported). Use `<style type="css" global>` for unscoped utility classes or CSS resets.
* **Mobile (`mobile`):** Flexbox/grid layout properties, spacing, colors, borders, and typography inside `<style>` compile directly into typed native layout stylesheets for Android and iOS.

```html
<style type="scss">
:host {
  display: block;
}

.panel {
  padding: 1rem;

  /* Targets elements projected inside <yield /> on Web */
  :deep(p) {
    line-height: 1.6;
  }
}
</style>
```

---

## 11. Server-Side Rendering (SSR) & Island Hydration

In `mvc` mode, `.gtx` supports unified full-stack execution where Go compiles components for high-throughput SSR and TypeScript hydrates interactive islands on the client.

### Hydration Directives
| Directive | Behavior |
| :--- | :--- |
| *(default / none)* | Static SSR HTML; hydrated immediately if component has `<script type="ts">` |
| `client:idle` | Hydrates when browser main thread is idle (`requestIdleCallback`) |
| `client:visible` | Hydrates when component enters the viewport (`IntersectionObserver`) |
| `client:interaction` | Hydrates on first pointer, focus, or keyboard event |
| `client:only` | Skips SSR; renders strictly in the browser |
| `server:only` | Renders strictly on the Go server; zero client JS shipped |

### Zero-Refetch State Serialization
During SSR, Go serializes active `signal()`, `resource()`, and `provide()` state into an embedded JSON payload:
```html
<script type="application/gtx-state" data-gtx-id="c0">{"active":"profile"}</script>
```
When the TypeScript client island hydrates, `signal()` and `resource()` automatically initialize from `<script type="application/gtx-state">` without triggering duplicate network fetches.

---

## 12. Forms & Form Validation

`.gtx` provides built-in signal-backed form management across Web and Mobile, emitting automatic CSS state classes (`.gtx-valid`, `.gtx-invalid`, `.gtx-touched`, `.gtx-dirty`, `.gtx-pending`) and ARIA attributes (`aria-invalid`) on Web.

### Schema Definition & Template Binding
```html
<script type="typescript">
import { createForm, validators } from '@framework/forms';

const loginForm = createForm({
  email: ['', [validators.required(), validators.email()]],
  password: ['', [validators.required(), validators.minLength(8)]],
});

async function handleSubmit() {
  if (!loginForm.valid()) {
    loginForm.markAllTouched();
    return;
  }
  await loginForm.submit(async (values) => {
    await fetch('/api/login', { method: 'POST', body: JSON.stringify(values) });
  });
}
</script>

<template>
  <form [form]="loginForm" (submit.prevent)="handleSubmit()">
    <label>
      Email
      <input type="email" [field]="loginForm.email" />
    </label>
    @if (loginForm.email.touched() && loginForm.email.errors()) {
      <span class="error">{{ loginForm.email.errors()[0].message }}</span>
    }

    <label>
      Password
      <input type="password" [field]="loginForm.password" />
    </label>

    <button type="submit" [disabled]="loginForm.submitting()">Sign In</button>
  </form>
</template>
```
* **Dynamic Arrays:** `createFieldArray()` manages repeatable field groups with `.push()`, `.remove(index)`, and `.move(from, to)`.
* **Progressive Enhancement:** When paired with a Go `<script type="go">` handler in `mvc` mode, `[form]` automatically emits `method="POST"` and `name` attributes so forms submit natively even before JS hydrates.

---

## 13. Pure-Go Multi-Target Compilation Pipeline

The `.gtx` toolchain is distributed as a **single self-contained Go binary** with zero Node.js runtime dependencies:

| Target Mode | CLI Command | Output Artifacts |
| :--- | :--- | :--- |
| **REST API** | `gtx build --app=api --mode=api` | Standalone Go HTTP/JSON server binary + generated OpenAPI 3.1 schema. |
| **Frontend SPA** | `gtx build --app=spa --mode=spa` | Static `index.html`, `esbuild` ESM chunks (compiled via TypeScript 7.1), and scoped CSS. |
| **Full-Stack MVC** | `gtx build --app=web --mode=mvc` | Single Go SSR binary with `//go:embed` island chunks, scoped CSS, and state serializers. |
| **Native Mobile** | `gtx build --app=mobile --mode=mobile` | Native Android (`.apk` / `.aab`) and iOS (`.ipa` / `.xcframework`) artifacts powered by Go mobile core + native UI bindings. |

---

## 14. Complete Harmonized End-to-End Example

### 1. `components/tabs.gtx` (Go SSR + Context Provider)
```html
<script type="go">
import (
  "framework/gtx"
  "app/shared"
)

var defaultTab = gtx.Input[string]("")
var active = gtx.Signal[string]("")
var tabChanged = gtx.Output[string]()

func initComponent() {
  active.Set(defaultTab())
  gtx.Provide(shared.TabsCtx, shared.TabsContext{
    Active: active,
    Select: func(id string) {
      active.Set(id)
      tabChanged.Emit(id)
    },
  })
}
</script>

<template>
  <div class="tabs">
    <div class="tab-bar"><yield $"nav" /></div>
    <div class="tab-body"><yield $"panels" /></div>
  </div>
</template>

<style type="css">
.tabs { border: 1px solid #e2e8f0; border-radius: 8px; }
.tab-bar { display: flex; gap: 0.5rem; border-bottom: 1px solid #e2e8f0; padding: 0.5rem; }
.tab-body { padding: 1rem; }
</style>
```

### 2. `components/tab-button.gtx` (TypeScript Interactive Consumer)
```html
<script type="typescript">
import { input, computed, inject } from '@framework/core';
import { TABS_CTX } from './shared/tabs-context';

const id = input.required<string>();
const ctx = inject(TABS_CTX);
const selected = computed(() => ctx.active() === id());

function selectTab() {
  ctx.select(id());
}
</script>

<template>
  <button
    type="button"
    [class.active]="selected()"
    [attr.aria-selected]="selected()"
    (click)="selectTab()">
    <yield />
  </button>
</template>

<style type="css">
button { padding: 0.5rem 1rem; border: none; background: transparent; cursor: pointer; }
button.active { font-weight: 600; border-bottom: 2px solid #2563eb; }
</style>
```

### 3. `components/tab-panel.gtx` (TypeScript Conditional Panel)
```html
<script type="typescript">
import { input, computed, inject } from '@framework/core';
import { TABS_CTX } from './shared/tabs-context';

const id = input.required<string>();
const ctx = inject(TABS_CTX);
const isActive = computed(() => ctx.active() === id());
</script>

<template>
  @if (isActive()) {
    <section class="panel"><yield /></section>
  }
</template>
```

### 4. Parent Page Usage (`pages/home-page.gtx`)
```html
<template>
  <Tabs [defaultTab]="'profile'" client:idle>
    <yield-group $"nav">
      <TabButton id="profile">Profile</TabButton>
      <TabButton id="settings">Settings</TabButton>
    </yield-group>

    <yield-group $"panels">
      <TabPanel id="profile"><p>Profile content</p></TabPanel>
      <TabPanel id="settings"><p>Settings content</p></TabPanel>
    </yield-group>
  </Tabs>
</template>
```