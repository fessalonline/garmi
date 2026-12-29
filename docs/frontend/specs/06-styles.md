# 06 — Styles

> **Status: design proposal** — see [`../README.md`](../README.md).

## Pure CSS only

No SCSS. No Less. No preprocessors. `GTX210`.

Rationale: the single-binary, zero-Node constraint is non-negotiable. No pure-Go SCSS/Less implementation is complete enough to ship. CSS nesting (native) covers the ergonomic gap.

## Scoped styles

```gtx
<style>
  .card {
    padding: 16px;
    border-radius: 8px;
    border: 1px solid var(--color-border, #ddd);
  }
  .card h2 {
    margin: 0 0 8px;
  }
</style>
```

The toolchain rewrites `.card` → `.card[data-gtx-<hash>]` and adds `data-gtx-<hash>` to the component's root element at render time.

## Global styles

```gtx
<style global>
  body {
    font-family: system-ui, sans-serif;
  }
</style>
```

Global styles are emitted once into the root stylesheet, deduplicated by hash. Prefer global styles in layout files, not components (`GTX-STY-010` warning).

## `:host` and `::slotted`

```gtx
<style>
  :host {
    display: block;
    padding: 16px;
  }
  :host(.active) {
    border-color: var(--color-accent);
  }
  ::slotted(h2) {
    margin: 0;
  }
</style>
```

- `:host` matches the component's root element.
- `:host(.class)` matches when the class is applied from the parent.
- `::slotted(selector)` matches direct children that were yielded in.

These are web-platform primitives and are preserved verbatim.

## `:deep()`

Escape hatch to style descendants inside `<yield />` content:

```gtx
<style>
  .card :deep(p) {
    line-height: 1.6;
    color: var(--color-fg-muted);
  }
</style>
```

Compiles to `[data-gtx-<hash>] p` — scoped to the component's subtree, applies to descendants.

## Design tokens

```gtx
<style>
  .card {
    padding: var(--space-md, 16px);
    color: var(--color-fg, #111);
    background: var(--color-bg-surface, white);
  }
</style>
```

CSS custom properties are the token mechanism. They cascade across component boundaries and are the only sanctioned cross-component style channel. Unknown `var(--token)` names emit `GTX-STY-020` (warning).

## Nesting, media queries, `@container`, `@layer`

All standard CSS works:

```gtx
<style>
  .grid {
    display: grid;
    grid-template-columns: 1fr;

    @media (min-width: 768px) {
      grid-template-columns: 1fr 1fr;
    }

    @container (min-width: 400px) {
      gap: 16px;
    }

    & > .cell {
      padding: 8px;
    }
  }

  @layer components {
    .card { /* ... */ }
  }
</style>
```

`esbuild` transpiles nesting for older targets.

## What is NOT allowed

| Pattern | Diagnostic | Alternative |
|---|---|---|
| `<style type="scss">` | `GTX210` | Pure CSS with nesting |
| `<style type="less">` | `GTX210` | Pure CSS with nesting |
| `@import "tailwind"` | `GTX212` | Import from `@garmi/design` |
| `:global(...)` | `GTX211` | `<style global>` |
| `>>>` / `/deep/` | `GTX-STY-041` | `:deep(...)` |
| Excessive inline `style=""` | `GTX-STY-050` (warning) | Prefer `<style>` blocks |

## Mobile style compilation

In `--mode=mobile`, `<style>` blocks compile flexbox, padding, margin, typography, border-radius, and color tokens into native layout attributes (Yoga for Android, native constraint properties for iOS). Unsupported CSS properties emit `GTX-STY-060` (warning) and are ignored.
