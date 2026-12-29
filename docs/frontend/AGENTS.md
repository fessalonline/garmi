# AGENTS.md — AI Agent Instructions for `.gtx`

> **Status: design proposal.** `.gtx` is not implemented yet; Garmi ships `.gox` today
> ([`project.md`](../../project.md) §5). Use this file to write or review the `.gtx` specs in
> this folder, and to author `.gtx` files once the toolchain exists. Do not apply these rules
> to `.gox` code.

You are authoring `.gtx` files. This file is your operating manual. Read it before writing any code.

## Golden rules (violations are compile errors)

1. **No `class` in TypeScript scripts.** Use `const`, `let`, `function`. → `GTX101`
2. **No reactive structs in Go scripts.** Use `var` and `func`. Plain data structs are OK. → `GTX102`
3. **No `this.` in TS, no method receivers in Go.** Reference declarations by bare name. → `GTX103`
4. **Explicit signal reads in templates.** Use `()` in TS (`{{ count() }}`, `@if (isActive())`) and `.Get()` in Go (`{{ count.Get() }}`, `@if (isActive.Get())`). Exception: `[(prop)]="sig"`. → `GTX104`
5. **`track` is mandatory on `@for`.** `@for (x of items(); track x.id)`. → `GTX106`
6. **Never use `func init()` in Go scripts.** Use `func initComponent()`. → `GTX201`
7. **Pure CSS only.** No SCSS, Less, or preprocessors. → `GTX210`
8. **One language per file.** TS or Go — not both. → `GTX-SYN-004`
9. **`<template>` is mandatory.** Every `.gtx` file must have exactly one `<template>`. → `GTX-SYN-003`
10. **Required inputs must be supplied by every parent.** → `GTX107`
11. **Exact identifier casing.** Template expressions use the casing declared in `<script>` (`var count = gtx.Signal[int](0)` → `{{ count.Get() }}`, never `{{ Count.Get() }}`). → `GTX202`
12. **No web-only HTML on mobile.** In `--mode=mobile`, use `@garmi/ui` primitives (`<View>`, `<Text>`, `<Button>`, …) or provide a `.android.gtx` / `.ios.gtx` override. → `GTX111`

## Template grammar quick reference

```html
<!-- Interpolation (TS: () / Go: .Get()) -->
{{ count() }}
{{ count.Get() }}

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
(click.stop)="toggle()"

<!-- Two-way: desugars to [value]="username()" + (valueChange)="username.set($event)" -->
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
<Dialog>
  <yield-group $"header"><Logo /><Nav /></yield-group>
  <p>Main body</p>
</Dialog>
<DataIterator [items]="rows()">
  @yield (item, index) { <p>{{ item.name }}</p> }
</DataIterator>

<!-- Navigation -->
<Link href="/app/users/42" prefetch="hover" activeClass="nav-active">View user</Link>
```

## Component structure

```text
my-component.gtx
├── <script type="ts" | "go">   ← flat top-level declarations (optional, max 1)
├── <template>                   ← markup, bindings, control flow (required, exact 1)
├── <style>                      ← pure CSS, scoped by default (optional, max 1)
└── <meta>                       ← pages only (optional, max 1)
```

## File naming and tags

- `components/user-card.gtx` → `<UserCard>` (auto-registered)
- `components/ui/tab-button.gtx` → `<TabButton>`
- Platform overrides: `.web.gtx`, `.android.gtx`, `.ios.gtx` (must match base interface → `GTX002`)
- `pages/home-page.gtx` → registered in `routes.go`, **not** auto-registered as a tag

## Role rules

| Location | Role | Constraint |
|---|---|---|
| `components/**/*.gtx` | Component | No `<meta>`, supports platform overrides |
| `pages/**/*.gtx` | Page | May use `<meta>`, `load()` / `action()`, no platform overrides |
| `routes.go` | Route tree | Not a `.gtx` file |

## Script primitives (identical across TS and Go)

| What you want | TypeScript | Go |
|---|---|---|
| Required prop | `input.required<T>()` | `gtx.InputRequired[T]()` |
| Optional prop | `input<T>(default)` | `gtx.Input[T](default)` |
| Local state | `signal<T>(init)` | `gtx.Signal[T](init)` |
| Derived | `computed(() => ...)` | `gtx.Computed(func() T { ... })` |
| Side effect | `effect(() => { ... })` | `gtx.Effect(func() { ... })` |
| Emit event | `output<T>()` → `.emit(v)` | `gtx.Output[T]()` → `.Emit(v)` |
| Async data | `resource(src, fn)` | `gtx.Resource(src, fn)` |
| Context | `createContext<T>('k')` | `gtx.CreateContext[T]("k")` |
| Route param | `param<T>('id')` | `router.Param[T]("id")` |
| Query param | `query<T>('tab', 'overview')` | `router.Query[T]("tab", "overview")` |

## Lifecycle

```typescript
function init()     { /* before render */ }
function mounted()  { /* after mount */ }
function destroy()  { /* cleanup */ }
```

```go
func initComponent() { /* before render */ }
func mounted()       { /* after mount */ }
func destroy()       { /* cleanup */ }
```

## What does NOT exist

Do **not** use:
- `useState`, `useEffect`, `ref`, `reactive` (React/Vue primitives)
- `@Component`, `@Input`, `@Output` (Angular decorators)
- `ngOnInit`, `ngOnChanges`, Vue `mounted` options
- `this.` or method receivers
- `class` or reactive structs
- `<slot>` (use `<yield />`), `<group>` (use `<yield-group>`)
- `v-if`, `v-for`, `*ngIf`, `*ngFor`, `onClick={}` (JSX)
- `<loader>`, `getServerSideProps`, `'use client'`
- `node_modules` or `import 'some-npm-package'`
- `os`, `fmt.Print*`, `net/http`, `syscall`, `reflect`, `unsafe` in Go client scripts

## When uncertain

1. Run `gtx check` — diagnostics are cheaper than guessing.
2. Use `gtx mcp` tools — `gtx.info.component` returns a component's exact inputs, outputs and yields; `gtx.validate.snippet` checks a snippet; `gtx.explain` explains a diagnostic.
3. Match the primitives table above — they are the only allowed names.

## Before you submit

- [ ] Sections in canonical order (`<script>`, `<template>`, `<style>`, `<meta>`)
- [ ] One language per file (`ts` or `go`)
- [ ] No `class` / no reactive `struct`
- [ ] No `this.` / no receivers
- [ ] Every reactive identifier in template uses `()` (TS) or `.Get()` (Go), with the declared casing
- [ ] `track` on every `@for`
- [ ] Every required input supplied by parent
- [ ] `<template>` present
- [ ] Pure CSS only
- [ ] Mobile targets use `@garmi/ui` primitives or overrides
- [ ] `gtx check` passes
