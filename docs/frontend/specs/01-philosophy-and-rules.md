# 01 — Philosophy & Golden Rules

> **Status: design proposal** — see [`../README.md`](../README.md).

## Design philosophy

`.gtx` is built on three principles:

1. **One file, one component, one mental model.** A `.gtx` file is a client component authored in one language (TS or Go), with identical primitives across both. The runtime has no dual modes, no RSC boundary, no `'use client'` pragma.
2. **AI-first ergonomics.** Flat top-level declarations, explicit signal reads, and deterministic `<yield />` rules are not stylistic choices — they are the properties that make correct code the statistically dominant output for LLM agents.
3. **Zero Node.js.** The toolchain is one Go binary. `tsgo` (TypeScript 7.1, Go API), esbuild (Go API), and Garmi's own Go→JS transpiler replace everything Node provides.

## Non-negotiable rules

### R1 — Flat top-level declarations

No `class` in TS. No reactive `struct` in Go. Use `const` / `let` / `function` and `var` / `func`. Enforced by `GTX101` / `GTX102`.

### R2 — No instance receivers

No `this.` in TS. No method receivers in Go. Top-level declarations reference one another by bare name. Enforced by `GTX103`.

### R3 — Explicit signal reads in templates

Every reactive identifier (signal, input, computed, resource, param, query) in a template uses `()` in TypeScript (`{{ count() }}`, `@if (isActive())`) and `.Get()` in Go (`{{ count.Get() }}`, `@if (isActive.Get())`). `[(prop)]="sig"` is the only exception. Enforced by `GTX104`.

### R4 — `track` on every `@for`

Mandatory. Reconciliation is deterministic, not inferred. Enforced by `GTX106`.

### R5 — Pure CSS

No SCSS, Less, or preprocessors. Enforced by `GTX210`.

### R6 — One language per file

`<script type="ts">` **or** `<script type="go">` — exactly one. Enforced by `GTX-SYN-004`.

### R7 — `<template>` mandatory

Every `.gtx` file must have a `<template>` section. Enforced by `GTX-SYN-003`.

### R8 — `<yield />` slot determinism

Deterministic child-count rules and all-or-nothing rules for `#n` numbered and `$"name"` named slots (`GTX105`, `GTX-SYN-005`, `GTX-SYN-006`). Required inputs must be supplied by every parent (`GTX107`).

### R9 — Interface equality for platform overrides

`.web.gtx` / `.android.gtx` / `.ios.gtx` must have identical inputs, outputs, and `<yield />` arity as the default component. Enforced by `GTX002`.

### R10 — No server actions in client scripts

`func load` / `func action` do not exist in `<script type="go">`. They live in `routes.go` (see 11-routing.md) and are not part of the component model.

### R11 — Exact identifier casing

Template expressions reference `<script>` identifiers with the exact casing declared there (`var count = gtx.Signal[int](0)` → `{{ count.Get() }}`). Enforced by `GTX202`.

### R12 — Cross-platform primitives on mobile

In `--mode=mobile`, raw web-only HTML tags are rejected unless the component has a `.android.gtx` / `.ios.gtx` override or uses `@garmi/ui` primitives. Enforced by `GTX111`.

## What "AI-first" means concretely

Garmi is optimized so that an LLM agent producing code it has seen in training data lands on valid `.gtx`:

| Agent tendency | Garmi response |
|---|---|
| Uses `class` and `this.` from React/Angular | Rejected by `GTX101`/`GTX103` with fix suggestion |
| Forgets `()` (TS) or `.Get()` (Go) on signals | Caught by `GTX104` — the rule is *visible*, not implicit |
| Uses `<slot>` from Vue | Rejected; fix suggests `<yield />` |
| Uses `v-if` / `*ngIf` | Rejected; fix suggests `@if` |
| Forgets `track` on loops | Caught by `GTX106` |
| Assumes SSR is implicit | Caught by hydration directive absence or explicit `client:only` |

## What "zero Node.js" means concretely

| Node replacement | Go alternative |
|---|---|
| `tsc` / `tsgo` | `tsgo` (Go API, `typescript-go` module) |
| `esbuild` (npm) | esbuild (Go API, `github.com/evanw/esbuild/pkg/api`) |
| `npm install` | `pkg/gtx/deps` — pure-Go resolver |
| `node_modules` | `gtx.mod` + `gtx.lock` + content-addressed cache |
| `sass` / `less` | Pure CSS only |
| `webpack` / `rollup` | esbuild |
| `jest` / `vitest` | Go `testing` for Go-mode + Playwright (external) for TS-mode |
| `eslint` / `prettier` | `gtx check` diagnostics |
| `next` / `vite` dev server | `gtx dev` |

## The one-sentence rule

**A `.gtx` file is one client component authored in one language (TS or Go), with one template grammar, one style grammar (pure CSS), and one runtime — and it compiles to one ES module plus optional Go SSR code.**
