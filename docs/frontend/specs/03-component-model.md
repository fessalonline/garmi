# 03 — Component Model

> **Status: design proposal** — see [`../README.md`](../README.md).

## Flat top-level declarations

Every `.gtx` file's `<script>` consists of flat top-level declarations — no class, no reactive struct.

### TypeScript

```typescript
import { input, output, signal, computed, effect, createContext, provide } from '@garmi/core';

const user = input.required<User>();
const count = signal(0);
const doubled = computed(() => count() * 2);
const changed = output<number>();

effect(() => console.log('count is', count()));

function increment() {
  count.update(n => n + 1);
  changed.emit(count());
}

function init() { /* before render */ }
function mounted() { /* after mount */ }
function destroy() { /* cleanup */ }
```

### Go

```go
package components

import "github.com/fessalonline/garmi/pkg/gtx"

var user    = gtx.InputRequired[*User]()
var count   = gtx.Signal[int](0)
var doubled = gtx.Computed(func() int { return count.Get() * 2 })
var changed = gtx.Output[int]()

func increment() {
  count.Update(func(n int) int { return n + 1 })
  changed.Emit(count.Get())
}

func initComponent() { /* before render */ }
func mounted()       { /* after mount */ }
func destroy()       { /* cleanup */ }
```

## The compiler's transformation

The compiler does not leave these as free-standing globals. It lifts them into per-instance scope internally:

### TS — module-scoped closure per instance

```typescript
// Generated (conceptual — not shown to the author)
export function createUserCard(props) {
  const user = createInput(props, 'user', { required: true });
  const count = createSignal(0);
  // ... body ...
  return { render, increment, destroy };
}
```

### Go — a lifted instance struct (SSR only)

```go
// Generated
type UserCardInstance struct {
  user    gtx.InputSignal[*User]
  count   *gtx.SignalState[int]
  doubled gtx.ComputedState[int]
  changed gtx.OutputEmitter[int]
  ctx     *gtx.RenderContext
}

func NewUserCardInstance(ctx *gtx.RenderContext) *UserCardInstance {
  c := &UserCardInstance{ ctx: ctx }
  c.user    = gtx.InputRequired[*User]()
  c.count   = gtx.Signal(0)
  c.doubled = gtx.Computed(func() int { return c.count.Get() * 2 })
  c.changed = gtx.Output[int]()
  return c
}

func (c *UserCardInstance) increment() {
  c.count.Update(func(n int) int { return n + 1 })
  c.changed.Emit(c.count.Get())
}
```

This transformation is invisible to the author. Top-level declarations are the authoring surface.

## Primitives

### Inputs

| Concept | TS | Go |
|---|---|---|
| Optional, zero default | `input<T>(undefined as any)` — discouraged | `gtx.Input[T]()` |
| Optional, custom default | `input<T>(default)` | `gtx.Input[T](default)` |
| Required | `input.required<T>()` | `gtx.InputRequired[T]()` |

Inputs are **read-only** inside the component. Writing to an input is `GTX-TS-010` / `GTX-GO-010`.

Required inputs unset at parent call site: `GTX107`.

### Outputs

| Concept | TS | Go |
|---|---|---|
| Emit | `output<T>()`, then `.emit(v)` | `gtx.Output[T]()`, then `.Emit(v)` |

Outputs are wired by the parent's template: `(selected)="onSelect($event)"`.

### Signals

| Concept | TS | Go |
|---|---|---|
| Create | `signal<T>(init)` | `gtx.Signal[T](init)` |
| Read | `sig()` | `sig.Get()` |
| Write | `sig.set(v)` | `sig.Set(v)` |
| Update | `sig.update(fn)` | `sig.Update(fn)` |
| Peek (untracked) | `sig.peek()` | `sig.Peek()` |
| Subscribe | `sig.subscribe(fn)` | `sig.Subscribe(fn)` |

### Computed

| Concept | TS | Go |
|---|---|---|
| Create | `computed(() => ...)` | `gtx.Computed(func() T { ... })` |
| Read | `c()` | `c.Get()` |

`computed` must be **synchronous**. Async derivation belongs in `resource()`.

### Effect

| Concept | TS | Go |
|---|---|---|
| Create | `effect(() => ...)` | `gtx.Effect(func() { ... })` |

Effects are side-effect-only. `effect` returns a disposer (`gtx.Effect` returns an `Unsubscribe`). Keep cleanup symmetrical: dispose in `destroy()`, or register `onUnmount` / `gtx.OnUnmount`.

### Resource

`resource(source, loader)` / `gtx.Resource(source, loader)` — reactive async data with cancellation, loading, error, and refetch.

```typescript
const userId = signal<string>('u_101');
const user = resource(
  () => userId(),
  async (id, { signal }) => {
    const res = await fetch(`/api/users/${id}`, { signal });
    return res.json();
  }
);
```

| Member | TS | Go |
|---|---|---|
| Value | `r.value()` | `r.Value()` |
| Loading | `r.loading()` | `r.Loading()` |
| Error | `r.error()` | `r.Error()` |
| Status | `r.status()` | `r.Status()` |
| Reload | `r.reload()` | `r.Reload()` |
| Mutate | `r.mutate(v)` | `r.Mutate(v)` |

### Context

```typescript
// shared/tabs-context.ts
import { createContext, Signal } from '@garmi/core';
export interface TabsContext {
  active: Signal<string>;
  select: (id: string) => void;
}
export const TABS_CTX = createContext<TabsContext>('tabs');
```

```go
// shared/tabs_context.go
package shared
import "github.com/fessalonline/garmi/pkg/gtx"
type TabsContext struct {
  Active *gtx.SignalState[string]
  Select func(id string)
}
var TabsCtx = gtx.CreateContext[TabsContext]("tabs")
```

Provider / consumer:

```typescript
provide(TABS_CTX, { active, select });
const ctx = inject(TABS_CTX);
```

```go
gtx.Provide(shared.TabsCtx, shared.TabsContext{ Active: active, Select: select })
var ctx = gtx.Inject(shared.TabsCtx)
```

## Lifecycle

| Hook | TS | Go | Runs on |
|---|---|---|---|
| Before render | `function init()` | `func initComponent()` | SSR, client, mobile |
| After mount | `function mounted()` | `func mounted()` | Client, mobile |
| Cleanup | `function destroy()` | `func destroy()` | Client, mobile |

`func init()` in a Go script is `GTX201` — use `initComponent()`.

## Template scope

The template resolves identifiers against the component's flat top-level scope. Imports are **not** visible unless bound to top-level declarations:

```typescript
// ❌ Invisible in template
import { formatDate } from '@garmi/format';

// ✅ Visible
const formatDate = (d: Date) => /* ... */;
```

```html
<!-- Both work -->
{{ formatDate(createdAt()) }}
{{ count() }}
```

Enforced by `GTX202`, which also catches identifiers written with the wrong casing.
