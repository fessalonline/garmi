# `@garmi/gtx-runtime` — JS Runtime API

> **Status: design proposal** — see [`../README.md`](../README.md).

The shared ESM runtime used by both TS-mode and Go-mode client code. TS authors import from `@garmi/core`, `@garmi/router` and `@garmi/forms`; those packages are implemented by this runtime, and the Go→JS transpiler imports it directly ([08-go-to-js-transpiler.md](../specs/08-go-to-js-transpiler.md)).

## Size budget

~15KB min+gzip. No Node APIs, no globals outside the DOM.

## Part 1 — Public exports

### Reactivity (`@garmi/core`)

```typescript
export function signal<T>(init: T, opts?: SignalOptions<T>): Signal<T>;
export function computed<T>(fn: () => T, opts?: ComputedOptions<T>): Computed<T>;
export function effect(fn: () => (() => void) | void): Disposer;
export function batch(fn: () => void): void;
export function untrack<T>(fn: () => T): T;

export interface Signal<T> {
  (): T;
  get(): T;
  set(v: T): void;
  update(fn: (v: T) => T): void;
  peek(): T;
  subscribe(fn: (v: T) => void): () => void;
}

export interface Computed<T> {
  (): T;
  get(): T;
  peek(): T;
}

export interface SignalOptions<T> { equals?: (a: T, b: T) => boolean }
export interface ComputedOptions<T> { equals?: (a: T, b: T) => boolean }
export type Disposer = () => void;
```

`effect` may return a cleanup function; it runs before the next execution and on dispose.

### Component primitives (`@garmi/core`)

```typescript
export function input<T>(def: T): Input<T>;
export namespace input {
  function required<T>(): Input<T>;
}

export interface Input<T> {
  (): T;
  get(): T;
  peek(): T;
  isSet(): boolean;
}

export function output<T>(): Output<T>;
export interface Output<T> {
  emit(v: T): void;
}

export function onMount(fn: () => void): void;
export function onUnmount(fn: () => void): void;
```

Authors normally declare the `init` / `mounted` / `destroy` functions instead ([03-component-model.md](../specs/03-component-model.md#lifecycle)); `onMount` / `onUnmount` are what the compiler wires them to.

### Resource (`@garmi/core`)

```typescript
export function resource<S, T>(
  source: () => S,
  loader: (s: S, opts: { signal: AbortSignal }) => Promise<T>,
  opts?: ResourceOptions<T>
): Resource<T>;

export interface Resource<T> {
  value(): T | undefined;
  loading(): boolean;
  error(): Error | null;
  status(): 'idle' | 'loading' | 'success' | 'error';
  reload(): Promise<void>;
  mutate(v: T): void;   // optimistic local update, no refetch
}

export interface ResourceOptions<T> {
  initial?: T;
  staleTime?: number;
  swr?: number;
}
```

### Context (`@garmi/core`)

```typescript
export function createContext<T>(name: string): Context<T>;
export function provide<T>(ctx: Context<T>, v: T): void;
export function inject<T>(ctx: Context<T>): T;

export interface Context<T> {
  readonly name: string;
  _brand?: T;
}
```

### Router (`@garmi/router`)

```typescript
export function param<T = string>(name: string): Signal<T>;
export function query<T = string>(name: string, def?: T): Signal<T>;
export function routeUrl(): Signal<string>;
export function navigate(path: string, opts?: { replace?: boolean; state?: unknown }): void;
export function onBeforeNavigate(fn: (to: string, from: string, cancel: () => void) => void): Disposer;
```

`<Link>` is a built-in component; see [11-routing.md](../specs/11-routing.md#61-link).

### Forms (`@garmi/forms`)

```typescript
export function createForm<T>(schema: FormSchema<T>): Form<T>;
export function createFieldArray<T>(init: T[]): FieldArray<T>;
export const validators: Validators;
```

See [12-forms.md](../specs/12-forms.md).

### DOM helpers (`@garmi/gtx-runtime`)

```typescript
export function focus(el: Element): void;
export function blur(el: Element): void;
export function scrollIntoView(el: Element, opts?: ScrollIntoViewOptions): void;
export function measure(el: Element): DOMRect;
export function onKey(key: string, fn: (e: KeyboardEvent) => void): () => void;
export function onResize(el: Element, fn: (rect: DOMRect) => void): () => void;
export function onIntersection(el: Element, fn: (e: IntersectionObserverEntry) => void, opts?: IntersectionObserverInit): () => void;
export function onClickOutside(el: Element, fn: () => void): () => void;
export function query<T extends Element>(sel: string, root?: Element): T | null;
export function queryAll<T extends Element>(sel: string, root?: Element): T[];
```

The DOM `query` lives in `@garmi/gtx-runtime`; the router's `query` lives in `@garmi/router`.

### Method mapping (Go ↔ JS)

| Go call | JS method |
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

### Semantic guarantees

- Signal reads inside a computed or render function participate in dependency tracking.
- `effect` re-runs synchronously after batched writes complete.
- `resource` aborts the previous fetch when its source changes.
- `untrack` prevents dependency registration.
- No globals, no timers by default, no DOM access outside helpers.

## Part 2 — Compiler-internal API

The compiler emits calls to these; authors never write them.

### Initialization

- `gtx.boot(rootComponent, serializedState)` — bootstraps the application in the browser. `rootComponent` is the root component's constructor (e.g. `pages.HomePage`); `serializedState` is the JSON from the `<script type="application/gtx-state">` tags ([07-ssr-and-hydration.md](../specs/07-ssr-and-hydration.md)).
- `gtx.register(name, componentDefinition)` — called by component bundles to register themselves.

### Lifecycle

Mapped from `init` / `mounted` / `destroy` (TS) or `initComponent` / `mounted` / `destroy` (Go) (D-014):

- `gtx.onInit(fn)` — runs before initial render.
- `gtx.onMount(fn)` — runs after the component mounts into the DOM.
- `gtx.onUnmount(fn)` — runs when the component is destroyed.

### Input wiring

- `gtx.input(props, 'name', defaultValue)` / `gtx.inputRequired(props, 'name')` — bind an author-declared input to the parent's props.

### Rendering

- `gtx.h(tagName, props, children)` — create an element node.
- `gtx.c(componentCtor, props, slots)` — instantiate a child component.
- `gtx.t(textValue)` — create a text node.

### Control flow

- `gtx.if(conditionFn, trueBlockFn, elseBlockFn)`
- `gtx.for(itemsFn, trackBy, itemFn)`
- `gtx.switch(keyFn, caseMap)`
- `gtx.defer(options, loadFn, placeholderFn, loadingFn, errorFn)`

### Bindings

- `gtx.bind(element, type, valueFn)` — properties, attributes, classes, styles.
- `gtx.on(element, eventName, handlerFn)` — events.
- `gtx.model(signal, element)` — two-way binding (`[(prop)]="sig"`), reading `signal()` and writing `signal.set(...)`.

### Composition (`<yield />`)

- `gtx.yield(name, scopeArgs)` — renders the parent's content for a slot. `name` is the slot name (`"header"`, or `"$default"` for the unnamed slot); `scopeArgs` holds the plain values passed to scoped yields (`{ item: x }`).
- `gtx.yieldGroup(name, vnodes)` — groups nodes for one slot.
