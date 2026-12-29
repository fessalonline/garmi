# 02 — File Format

> **Status: design proposal** — see [`../README.md`](../README.md).

## Envelope

A `.gtx` file consists of up to four sections in **canonical order**:

```gtx
<script type="ts | go">
  // flat top-level declarations
</script>

<template>
  <!-- markup -->
</template>

<style>
  /* pure CSS */
</style>

<meta>
  <!-- pages only -->
</meta>
```

| Section | Required | Multiplicity | Applies to |
|---|---|---|---|
| `<script>` | No | 0 or 1 | All roles |
| `<template>` | **Yes** | Exactly 1 | All roles |
| `<style>` | No | 0 or 1 | All roles |
| `<meta>` | No | 0 or 1 | Pages only |

## Rules

- Sections appear in **canonical order**. Out-of-order: `GTX-SYN-001` (auto-fixable).
- Duplicate sections: `GTX-SYN-002`.
- Missing `<template>`: `GTX-SYN-003`.
- Two `<script>` sections: `GTX-SYN-004`.
- `<meta>` outside a page: `GTX-META-002` / role validation error.
- Comments between sections (`<!-- ... -->`) are allowed.
- Sections must be **top-level** — `<template>` inside `<script>` is not a directive; it is a diagnostic.

## `<script>` type attribute

| Value | Meaning |
|---|---|
| `ts`, `typescript` | TypeScript mode |
| `go`, `golang` | Go mode |

Two script sections (any combination) → `GTX-SYN-004`.

## `<style>` type attribute

| Value | Status |
|---|---|
| `css` (or omitted) | ✅ Pure CSS |
| `scss` | ❌ `GTX210` |
| `less` | ❌ `GTX210` |

The `global` attribute (boolean, no value) opts out of scoping: `<style global>`.

## `<meta>` contents

Parsed as a TypeScript object-literal body (braces omitted — the section provides them). Type-checked by the content mapper.

```gtx
<meta>
  title: 'Product Details',
  description: 'View product specifications',
  layout: 'shop',
  guards: ['auth'],
  cache: { maxAge: 60, swr: 300 },
  prerender: false,
  revalidate: 3600,
</meta>
```

| Field | Type | Purpose |
|---|---|---|
| `title` | `string` | `<title>` |
| `description` | `string` | `<meta name="description">` |
| `layout` | `string` | Named layout (default: nearest ancestor) |
| `guards` | `string[]` | Named guards from `lib/guards.ts` |
| `cache` | `{ maxAge: number; swr?: number }` | Response cache headers |
| `prerender` | `boolean` | Static-generate at build |
| `revalidate` | `number` | ISR interval (seconds) |
| `redirect` | `string` | Permanent (308) redirect |

Empty `<meta>`: `GTX-META-001` (warning). Unknown field: `GTX-META-002`. Type mismatch: `GTX-META-003`.

## File naming

- **Components:** `kebab-case.gtx` in `components/**/` → PascalCase tag
- **Pages:** `kebab-case.gtx` in `pages/**/` → registered in `routes.go`
- **Platform overrides:** `name.web.gtx`, `name.android.gtx`, `name.ios.gtx`

## Extension

`.gtx` — Go TypeScript eXtended.
