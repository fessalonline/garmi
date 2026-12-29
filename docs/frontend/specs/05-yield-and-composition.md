# 05 — `<yield />` and Composition

> **Status: design proposal** — see [`../README.md`](../README.md).

`<yield />` is `.gtx`'s content projection primitive. It replaces React's `props.children` / `cloneElement` / render props, Vue's `<slot>` / scoped slots, and Angular's `<ng-content>` / `ngTemplateOutlet`.

## Provider side

### Zero yields — closed component

```gtx
<template>
  <div><strong>Closed</strong></div>
</template>
```

Passing children to a closed component is an error (`GTX105`).

### One yield — accepts any number of children

```gtx
<template>
  <div class="wrapper">
    <yield />
  </div>
</template>
```

```gtx
<!-- Zero children -->
<Wrapper />

<!-- One child -->
<Wrapper><p>Hello</p></Wrapper>

<!-- N children -->
<Wrapper><p>A</p><p>B</p><p>C</p></Wrapper>
```

Renders children sequentially, in order.

### N yields — sequential

```gtx
<template>
  <header><yield /></header>
  <main><yield /></main>
</template>
```

With two or more unnamed, unnumbered `<yield />` tags, the component accepts `0` up to `N` children (`N` = number of `<yield />` tags) and fills the slots in order. Trailing slots are optional. Passing more than `N` children is `GTX105`.

### N yields — positional (deprecated)

```gtx
<template>
  <header><yield #1 /></header>
  <main><yield #2 /></main>
  <footer><yield #3 /></footer>
</template>
```

```gtx
<Layout>
  <h1 #1>Title</h1>
  <p #2>Body</p>
  <small #3>Footer</small>
</Layout>
```

All-or-nothing rule: if `#n` appears on one child, it must appear on all children in that scope (`GTX105`). Trailing yields may be omitted. Numbered slots are deprecated in v1 and scheduled for removal in v2.

### Named yields

```gtx
<template>
  <header><yield $"header" /></header>
  <main><yield /></main>
  <footer><yield $"footer" /></footer>
</template>
```

```gtx
<Layout>
  <yield-group $"header"><h1>Title</h1></yield-group>
  <p>Body (default)</p>
  <yield-group $"footer"><small>© 2026</small></yield-group>
</Layout>
```

All-or-nothing / grouping rules apply: content targeting named slots must use `<yield-group $"name">` (`GTX-SYN-005`), and `<yield-group>` cannot be used when the target component defines no named slots (`GTX-SYN-006`).

### Grouped yields

```gtx
<template>
  <header><yield $"header" /></header>
  <main><yield /></main>
</template>
```

```gtx
<Layout>
  <yield-group $"header">
    <Logo />
    <Nav />
  </yield-group>
  <p>Body</p>
</Layout>
```

`<yield-group>` projects multiple elements into a single named slot. (The numbered form `<yield-group #n>` exists only while numbered slots are supported.)

## Scoped yields

Data passing from provider to consumer.

### Provider

```gtx
<!-- components/data-list.gtx -->
<script type="ts">
import { input } from '@garmi/core';
const items = input.required<Item[]>();
</script>

<template>
  <ul>
    @for (item of items(); track item.id) {
      <li>
        <yield [item]="item" [index]="$index" />
      </li>
    }
  </ul>
</template>
```

### Consumer

```gtx
<DataList [items]="rows()">
  @yield (item, index) {
    <span class="rank">#{{ index + 1 }}</span>
    <strong>{{ item.name }}</strong>
  }
</DataList>
```

### Rules

- `@yield (params) { ... }` matches the provider's default `<yield [a]="..." [b]="..." />`.
- `@yield $"name" (params) { ... }` matches `<yield $"name" [a]="..." [b]="..." />`.
- Params are plain values, not signals — no `()` in the consumer (`{{ item.name }}`).
- Types are inferred from the provider's `[prop]` binding expressions.
- Param count must match provider binding count (`GTX108`).
- `@yield` params are isolated — cannot reference the consumer's outer template scope (`GTX109`).
- If the provider's `<yield />` has no bindings, `@yield` with no params is equivalent to plain children.

### Type inference example

```gtx
<!-- Provider: item is Item, index is number -->
<yield [item]="item" [index]="$index" />
```

```gtx
<!-- Consumer: item inferred as Item, index as number -->
@yield (item, index) {
  <strong>{{ item.name }}</strong>   <!-- ok -->
  <span>{{ index + 1 }}</span>        <!-- ok -->
  <span>{{ item.nonexistent }}</span> <!-- error, precise span -->
}
```

### Named scoped yields

```gtx
<!-- components/tabs.gtx -->
<template>
  <nav><yield $"nav" [active]="active()" [select]="setActive" /></nav>
  <main><yield $"panel" [active]="active()" /></main>
</template>
```

```gtx
<!-- usage -->
<Tabs>
  @yield $"nav" (active, select) {
    <button [class.on]="active === 'a'" (click)="select('a')">A</button>
    <button [class.on]="active === 'b'" (click)="select('b')">B</button>
  }
  @yield $"panel" (active) {
    @if (active === 'a') { <p>Panel A</p> }
    @if (active === 'b') { <p>Panel B</p> }
  }
</Tabs>
```

## What `<yield />` does not support

| React pattern | Status | Alternative |
|---|---|---|
| `React.Children.map` | ❌ | Iterate a data-array prop with `@for` |
| `React.Children.toArray` | ❌ | Same |
| `React.Children.count` | ❌ | Pass a count prop |
| `React.cloneElement` | ❌ | Scoped yields |
| `children` as function | ❌ | Scoped yields |
| `props.children ?? fallback` | ✅ | `<yield>fallback</yield>` |

The rule: children are positional, not values. Pass data arrays for iteration; pass scoped yields for per-child rendering.

## Fallback content

```gtx
<template>
  <header>
    <yield $"header">
      <h1>Untitled</h1>
    </yield>
  </header>
  <main>
    <yield>
      <p>Empty content</p>
    </yield>
  </main>
</template>
```

```gtx
<!-- No header provided — fallback rendered -->
<Layout><p>Body</p></Layout>

<!-- Header provided — fallback skipped -->
<Layout><yield-group $"header"><h1>Title</h1></yield-group><p>Body</p></Layout>
```

## Comparison

| Concept | React | Vue | Angular | `.gtx` |
|---|---|---|---|---|
| Default children | `props.children` | `<slot />` | `<ng-content>` | `<yield />` |
| Multiple | multiple props | named slots | named ng-content | `<yield $"name" />` |
| Consumer marks | `children={}` | `<template #x>` | `select="[x]"` | `<yield-group $"name">` |
| Fallback | `?? <Default />` | `<slot>fallback</slot>` | — | `<yield>fallback</yield>` |
| Data to child | `cloneElement` | scoped slots | `ngTemplateOutlet` | `<yield [prop]="…" />` + `@yield (prop) { }` |
| Iterate children | `Children.map` | `$slots` | `@ContentChildren` | ❌ — use data-array props |
| Static analysis | limited | good | good | exact (`tsgo`) |
