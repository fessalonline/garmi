# 16 — Platform Overrides

> **Status: design proposal** — see [`../README.md`](../README.md).

## Rules

A `.gtx` component may provide platform-specific implementations:

- `tab-button.gtx` — default (used on all platforms)
- `tab-button.web.gtx` — Web override (`spa`, `mvc`)
- `tab-button.android.gtx` — Android override (`mobile` / `--platform=android`)
- `tab-button.ios.gtx` — iOS override (`mobile` / `--platform=ios`)

At compile time, the appropriate file is resolved based on the target platform: `<name>.<platform>.gtx` takes precedence over `<name>.gtx`. Two files resolving to the same tag at the same precedence are `GTX001`.

Overrides may bind directly to native platform APIs (biometrics, camera, push notifications, haptics).

## Interface equality (mandatory)

Platform overrides **must** have identical interface to the default:

- Same `input.required` / `input` set (names and types)
- Same `output` set (names and types)
- Same `<yield />` arity (0, 1, N, or named set)
- Same behavior contract for events

Mismatch: `GTX002`.

## Example

### Default — `components/tab-button.gtx`

```gtx
<script type="ts">
import { input, inject, computed } from '@garmi/core';
import { TABS_CTX } from '../lib/services/tabs';

const id = input.required<string>();
const ctx = inject(TABS_CTX);
const selected = computed(() => ctx.active() === id());

function selectTab() { ctx.select(id()); }
</script>

<template>
  <button [class.active]="selected()" (click)="selectTab()">
    <yield />
  </button>
</template>

<style>
  button { padding: 8px 16px; }
  button.active { font-weight: 600; }
</style>
```

### Web override — `components/tab-button.web.gtx`

```gtx
<script type="ts">
import { input, inject, computed } from '@garmi/core';
import { TABS_CTX } from '../lib/services/tabs';

const id = input.required<string>();
const ctx = inject(TABS_CTX);
const selected = computed(() => ctx.active() === id());

function selectTab() { ctx.select(id()); }
</script>

<template>
  <button type="button" [class.active]="selected()" [attr.aria-selected]="selected()" (click)="selectTab()">
    <yield />
  </button>
</template>

<style>
  button {
    padding: 8px 16px;
    background: transparent;
    border: none;
    border-bottom: 2px solid transparent;
    cursor: pointer;
  }
  button.active {
    font-weight: 600;
    border-bottom-color: var(--color-accent, #2563eb);
  }
</style>
```

Same inputs (`id`), same yields (one), same behavior (emits `selectTab`). Different rendering.

### Android override — `components/tab-button.android.gtx`

```gtx
<script type="go">
import "github.com/fessalonline/garmi/pkg/gtx"

var id = gtx.InputRequired[string]()
var ctx = gtx.Inject(TabsCtx)
var selected = gtx.Computed(func() bool { return ctx.Active.Get() == id.Get() })

func selectTab() { ctx.Select(id.Get()) }
</script>

<template>
  <Button [style.fontWeight]="selected.Get() ? 'bold' : 'normal'" (press)="selectTab()">
    <yield />
  </Button>
</template>
```

Same interface, native primitives.

## Diagnostics

| Code | Meaning |
|---|---|
| `GTX002` | Override interface mismatch (input, output, or yield arity differ) |
| `GTX108` | Override yield binding mismatch |
| `GTX111` | Web-only HTML tag in `--mode=mobile` without an override |

## Rule of thumb

Platform overrides should be rare. Prefer a single component using `@garmi/ui` primitives (`<View>`, `<Text>`, `<Button>`, `<TextInput>`, `<ScrollView>`, `<Image>`) that compile to semantic HTML on Web and native views on Mobile. Override only when a platform's idiom is genuinely different (e.g., tab bar on iOS vs. horizontal tabs on Web).
