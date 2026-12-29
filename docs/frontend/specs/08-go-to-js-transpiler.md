# 08 — Go → JS Transpiler

> **Status: design proposal** — see [`../README.md`](../README.md).

## Overview

`<script type="go">` in `.gtx` files compiles to **two artifacts**:

1. **Go struct** (Stage 2) — for SSR, per Go page instance
2. **ES2026 module** (Stage 3b) — for client hydration and SPA

Both from the same source. Compiler ensures semantic equivalence.

## Runtime library

`@garmi/gtx-runtime` — pure ESM, ~15KB min+gzip.

Provides:
- `Signal<T>`, `Computed<T>`, `Input<T>`, `OptInput<T>`, `Output<T>`, `Resource<T>`, `Effect`, `Context`, `Form`
- DOM helpers: `onKey`, `onResize`, `focus`, `query`, etc.

No Node APIs. No globals outside the DOM.

**Shared by both TS and Go modes.** TS mode imports directly (`import { signal } from '@garmi/core'`). Go mode imports via the transpiler (which emits `import { signal as __gtxSignal } from '@garmi/gtx-runtime'`).

## Module structure

`pkg/gtx/transpiler`:

- Uses `go/parser` + `go/types` + `go/ast` + `go/token`
- Custom importer for `pkg/gtx`, `pkg/gtx/dom`, `pkg/gtx/format`, `pkg/gtx/forms`, `pkg/gtx/router`
- Walks AST, type-checks, emits ESM
- Source maps back to `.gtx` spans

## Subset restrictions

### Supported

| Feature | Notes |
|---|---|
| Function declarations, closures | ✅ |
| `var`, `const`, `:=` | ✅ |
| `if`, `for`, `switch`, `return` | ✅ |
| Structs with methods | ✅ |
| Interfaces | ✅ |
| Slices, maps, arrays | ✅ |
| Pointers (as references) | ✅ |
| Multiple return values | ✅ |
| `defer` | Synthesized to `try/finally` |
| Generics | Monomorphized |
| Basic types | ✅ |
| `strings`, `strconv`, `fmt.Sprintf/Errorf`, `sort`, `slices`, `maps`, `math`, `time.Now/Since/Sleep`, `errors` | ✅ |

### Rejected

| Feature | Diagnostic | Rationale |
|---|---|---|
| Goroutines, channels, `select` | `GTX220` | Single-threaded browser model |
| `reflect`, `unsafe` | `GTX221` | No runtime reflection in JS |
| `os`, `syscall`, `io`, `net`, `context`, `sync`, `runtime`, `cgo` | `GTX222` | Server-only |
| `fmt.Print*` (stdout) | `GTX223` | Not available |
| Package-level `func init()` | `GTX201` | Collision; use `initComponent()` |
| Unsupported generic pattern | `GTX224` | Not monomorphizable |
| Unresolvable method call | `GTX225` | Not in subset |

## Method mapping

The transpiler maps Go method names to idiomatic JS methods in the runtime:

| Go call | Emitted JS |
|---|---|
| `sig.Get()` | `sig()` / `sig.get()` |
| `sig.Set(v)` | `sig.set(v)` |
| `sig.Update(fn)` | `sig.update(fn)` |
| `sig.Peek()` | `sig.peek()` |
| `out.Emit(v)` | `out.emit(v)` |
| `inp.Get()` | `inp()` / `inp.get()` |
| `r.Value()` | `r.value()` |
| `r.Loading()` | `r.loading()` |
| `r.Error()` | `r.error()` |
| `r.Status()` | `r.status()` |
| `r.Reload()` | `r.reload()` |
| `r.Mutate(v)` | `r.mutate(v)` |
| `gtx.OnMount(fn)` | `onMount(fn)` |
| `gtx.OnUnmount(fn)` | `onUnmount(fn)` |

The runtime is authored in TypeScript with idiomatic JS method names. The transpiler's emitter table is the bridge.

## Example

### Source

```gtx
<script type="go">
import "github.com/fessalonline/garmi/pkg/gtx"

var count   = gtx.Signal[int](0)
var doubled = gtx.Computed(func() int { return count.Get() * 2 })

func increment() {
  count.Update(func(n int) int { return n + 1 })
}
</script>

<template>
  <p>{{ count.Get() }} / {{ doubled.Get() }}</p>
  <button (click)="increment()">+1</button>
</template>
```

### Emitted JS (conceptual)

```javascript
import { signal as __gtxSignal, computed as __gtxComputed }
  from '@garmi/gtx-runtime';

const count   = __gtxSignal(0);
const doubled = __gtxComputed(() => count.get() * 2);

function increment() {
  count.update(n => n + 1);
}

export const __component = { count, doubled, increment };
```

The template compiler emits the render function that reads `count.get()` / `doubled.get()` and attaches `increment` to the button's click handler.

### SSR equivalence

The same Go source produces the SSR struct:

```go
type CounterInstance struct {
  count   *gtx.SignalState[int]
  doubled gtx.ComputedState[int]
}

func (c *CounterInstance) increment() {
  c.count.Update(func(n int) int { return n + 1 })
}
```

Both artifacts share the source. Compiler verifies method signatures match between runtime and SSR.

## Modules to implement

| Module | Responsibility |
|---|---|
| `pkg/gtx/transpiler` | Go→JS lowering (main) |
| `pkg/gtx/transpiler/importer` | Custom import resolver for `pkg/gtx` etc. |
| `pkg/gtx/transpiler/stdlib` | Stdlib subset (strings, sort, math, ...) |
| `pkg/gtx/transpiler/emitter` | ESM output |
| `pkg/gtx/transpiler/sourcemap` | `.gtx` span mapping |
