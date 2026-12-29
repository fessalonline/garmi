schemas/manifest.schema.json
json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://gtx.dev/schemas/manifest.schema.json",
  "title": "GTX Component Manifest",
  "type": "object",
  "properties": {
    "name": { "type": "string" },
    "tag": { "type": "string", "pattern": "^[A-Z][a-zA-Z0-9]*$" },
    "path": { "type": "string" },
    "language": { "enum": ["ts", "go"] },
    "role": { "enum": ["component", "page", "layout", "error"] },
    "inputs": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {
          "name": { "type": "string" },
          "type": { "type": "string" },
          "required": { "type": "boolean" },
          "default": {}
        },
        "required": ["name", "type", "required"]
      }
    },
    "outputs": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {
          "name": { "type": "string" },
          "type": { "type": "string" }
        },
        "required": ["name", "type"]
      }
    },
    "yields": {
      "type": "object",
      "properties": {
        "count": { "type": "integer", "minimum": 0 },
        "named": { "type": "array", "items": { "type": "string" } },
        "scoped": {
          "type": "array",
          "items": {
            "type": "object",
            "properties": {
              "slot": { "type": "string" },
              "params": {
                "type": "array",
                "items": {
                  "type": "object",
                  "properties": {
                    "name": { "type": "string" },
                    "type": { "type": "string" }
                  }
                }
              }
            }
          }
        }
      }
    },
    "contexts": {
      "type": "array",
      "items": { "type": "string" }
    },
    "examples": {
      "type": "array",
      "items": { "type": "string" }
    }
  },
  "required": ["name", "tag", "path", "language", "role", "inputs", "outputs", "yields"]
}
schemas/diagnostic.schema.json
json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://gtx.dev/schemas/diagnostic.schema.json",
  "title": "GTX Diagnostic",
  "type": "object",
  "properties": {
    "code": { "type": "string", "pattern": "^GTX[0-9A-Z-]+$" },
    "severity": { "enum": ["error", "warning", "info"] },
    "message": { "type": "string" },
    "file": { "type": "string" },
    "span": {
      "type": "object",
      "properties": {
        "startLine": { "type": "integer" },
        "startCol": { "type": "integer" },
        "endLine": { "type": "integer" },
        "endCol": { "type": "integer" }
      },
      "required": ["startLine", "startCol", "endLine", "endCol"]
    },
    "rule": { "type": "string" },
    "fix": {
      "type": "object",
      "properties": {
        "type": { "enum": ["patch", "replacement", "none"] },
        "unifiedDiff": { "type": "string" },
        "replacement": { "type": "string" }
      }
    },
    "confidence": { "type": "number", "minimum": 0, "maximum": 1 },
    "related": {
      "type": "array",
      "items": { "$ref": "#" }
    }
  },
  "required": ["code", "severity", "message", "file", "span", "rule", "confidence"]
}
runtime/gtx-runtime-api.md
markdown
# `@framework/gtx-runtime` — JS Runtime API

Shared ESM runtime used by both TS-mode and Go-mode client code.

## Size budget

~15KB min+gzip.

## Exports

### Reactivity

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
Component primitives
typescript
export function input<T>(def: T): Input<T>;
export function inputRequired<T>(): Input<T>;

export interface Input<T> {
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
Resource
typescript
export function resource<S, T>(
  source: () => S,
  loader: (s: S, opts: { signal: AbortSignal }) => Promise<T>,
  opts?: ResourceOptions<T>
): Resource<T>;

export interface Resource<T> {
  value: T | undefined;       // getter
  loading: boolean;           // getter
  error: Error | null;        // getter
  status: 'idle' | 'loading' | 'success' | 'error';
  reload(): Promise<void>;
  mutate(v: T): void;
}

export interface ResourceOptions<T> {
  initial?: T;
  staleTime?: number;
  swr?: number;
}
Context
typescript
export function createContext<T>(name: string): Context<T>;
export function provide<T>(ctx: Context<T>, v: T): void;
export function inject<T>(ctx: Context<T>): T;

export interface Context<T> {
  readonly name: string;
  _brand?: T;
}
DOM helpers
typescript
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
Router
typescript
export function param<T = string>(name: string): Signal<T>;
export function query<T = string>(name: string, def?: T): Signal<T>;
export function routeUrl(): Signal<string>;
export function navigate(path: string, opts?: { replace?: boolean; state?: unknown }): void;
Forms
typescript
export function createForm<T>(schema: FormSchema<T>): Form<T>;
export function createFieldArray<T>(init: T[]): FieldArray<T>;
export const validators: Validators;
Method-mapping table (Go ↔ JS)
Go call	JS method
sig.Get()	sig.get()
sig.Set(v)	sig.set(v)
sig.Update(fn)	sig.update(fn)
sig.Peek()	sig.peek()
out.Emit(v)	out.emit(v)
inp.Get()	inp.get()
r.Value()	r.value
r.Loading()	r.loading
r.Error()	r.error
r.Reload()	r.reload()
Semantic guarantees
Signal reads inside a computed or render function participate in dependency tracking.

effect re-runs synchronously after batch writes complete.

resource aborts the previous fetch when source changes.

untrack prevents dependency registration.

No globals, no timers by default, no DOM access outside helpers.

text

---

## `runtime/gtx-go-api.md`

```markdown
# `framework/gtx` — Go Runtime API

The Go runtime used in `<script type="go">` and (in `mvc`/`spa`) SSR.

## Imports

```go
import (
  "framework/gtx"
  "framework/dom"
  "framework/format"
)
Reactivity
go
type Signal[T any] struct { /* ... */ }
func NewSignal[T any](init T) *Signal[T]
func (s *Signal[T]) Get() T
func (s *Signal[T]) Set(v T)
func (s *Signal[T]) Update(fn func(T) T)
func (s *Signal[T]) Peek() T
func (s *Signal[T]) Subscribe(fn func(T)) Unsubscribe
func (s *Signal[T]) Call() T  // sugar for Get

type Computed[T any] struct { /* ... */ }
func NewComputed[T any](fn func() T) *Computed[T]
func (c *Computed[T]) Get() T
func (c *Computed[T]) Peek() T

func Batch(fn func())
func Untrack[T any](fn func() T) T
func Effect(fn func()) Unsubscribe

type Unsubscribe func()
Component primitives
go
type Input[T any] struct { /* ... */ }
func NewInput[T any](def T) *Input[T]
func (i *Input[T]) Get() T
func (i *Input[T]) Peek() T
func (i *Input[T]) IsSet() bool

type InputRequired[T any] struct { /* ... */ }
func NewInputRequired[T any]() *InputRequired[T]
func (i *InputRequired[T]) Get() T

type Output[T any] struct { /* ... */ }
func NewOutput[T any]() *Output[T]
func (o *Output[T]) Emit(v T)

func OnMount(fn func())
func OnUnmount(fn func())

type ViewChild[T any] struct { /* ... */ }
func (v *ViewChild[T]) Get() T
func (v *ViewChild[T]) IsSet() bool
Resource
go
type Resource[T any] struct { /* ... */ }
func NewResource[S, T any](source func() S, loader func(S) (T, error)) *Resource[T]
func (r *Resource[T]) Value() T
func (r *Resource[T]) Loading() bool
func (r *Resource[T]) Error() error
func (r *Resource[T]) Status() ResourceStatus
func (r *Resource[T]) Reload()
func (r *Resource[T]) Mutate(v T)

type ResourceStatus int
const (
  ResourceIdle ResourceStatus = iota
  ResourceLoading
  ResourceSuccess
  ResourceError
)
Context
go
type Context[T any] struct { /* ... */ }
func CreateContext[T any](name string) *Context[T]
func Provide[T any](ctx *Context[T], v T)
func Inject[T any](ctx *Context[T]) T
Router primitives
go
func Param[T any](name string) Signal[T]
func Query[T any](name string, def T) Signal[T]
func URL() Signal[string]
func Navigate(path string, opts NavigateOptions)
func Redirect(path string)  // panics; caught by framework
Fetch helpers
go
func FetchJSON[T any](url string) (T, error)
func FetchText(url string) (string, error)
func FetchBytes(url string) ([]byte, error)
func PostJSON[T any](url string, body any) (T, error)
func PutJSON[T any](url string, body any) (T, error)
func DeleteJSON(url string) error
func WebSocket(url string) (*Conn, error)
DOM helpers (framework/dom)
go
type Element struct { /* ... */ }
func (e *Element) Focus()
func (e *Element) Blur()
func (e *Element) Value() string
func (e *Element) SetValue(s string)
func (e *Element) TextContent() string
func (e *Element) SetTextContent(s string)
func (e *Element) GetAttribute(name string) string
func (e *Element) SetAttribute(name, value string)
func (e *Element) AddClass(name string)
func (e *Element) RemoveClass(name string)
func (e *Element) ToggleClass(name string)
func (e *Element) HasClass(name string) bool
func (e *Element) ScrollIntoView(opts *ScrollOpts)
func (e *Element) Measure() DOMRect
func (e *Element) AddEventListener(event string, fn func(*Event)) Unsubscribe

func Focus(e *Element)
func ScrollIntoView(e *Element, opts *ScrollOpts)
func OnKey(key string, fn func(*KeyboardEvent)) Unsubscribe
func OnResize(e *Element, fn func(DOMRect)) Unsubscribe
func OnIntersection(e *Element, fn func(*IntersectionEntry), opts *IntersectionOpts) Unsubscribe
func OnClickOutside(e *Element, fn func()) Unsubscribe
func Query(selector string, root *Element) *Element
func QueryAll(selector string, root *Element) []*Element
Format (framework/format)
go
func Date(t time.Time, style DateStyle, locale string) string
func Number(n float64, style NumberStyle, locale string) string
func Relative(t time.Time, locale string) string
func Bytes(n int64) string
Lifecycle interfaces
go
type Init interface { Init() }
type Mounted interface { Mounted() }
type Destroy interface { Destroy() }
The framework calls these if implemented.

Method-mapping table (Go ↔ JS)
See runtime/gtx-runtime-api.md.

Subset restrictions
See specs/08-go-to-js-transpiler.md.

text

---

## `examples/counter.gtx`

```gtx
<script type="ts">
import { input, signal, computed, output } from '@framework/core';

const title = input.required<string>();
const step  = input<number>(1);
const count = signal<number>(0);
const doubled = computed(() => count() * 2);
const changed = output<number>();

function increment() {
  count.update(n => n + step());
  changed.emit(count());
}

function reset() {
  count.set(0);
  changed.emit(0);
}
</script>

<template>
  <div class="counter">
    <h2>{{ title() }}</h2>
    <p>Count: {{ count() }} | Doubled: {{ doubled() }}</p>
    <div class="actions">
      <button (click)="increment()">+{{ step() }}</button>
      <button (click)="reset()">Reset</button>
    </div>
    <yield />
  </div>
</template>

<style>
  .counter {
    padding: 16px;
    border-radius: 8px;
    border: 1px solid var(--color-border, #ddd);
  }
  h2 { margin: 0 0 8px; }
  .actions { display: flex; gap: 8px; margin-top: 12px; }
  button {
    padding: 8px 16px;
    border-radius: 4px;
    border: 1px solid var(--color-border);
    background: var(--color-bg);
    cursor: pointer;
  }
</style>
examples/tabs.gtx
gtx
<script type="go">
import "framework/gtx"

var defaultTab = gtx.Input[string]("")
var active     = gtx.Signal[string]("")
var tabChanged = gtx.Output[string]()

func initComponent() {
  active.Set(defaultTab())
}

func selectTab(id string) {
  active.Set(id)
  tabChanged.Emit(id)
}
</script>

<template>
  <div class="tabs">
    <div class="tab-bar">
      <yield $"nav" [active]="active()" [select]="selectTab" />
    </div>
    <div class="tab-body">
      <yield $"panel" [active]="active()" />
    </div>
  </div>
</template>

<style>
  .tabs {
    border: 1px solid var(--color-border, #e2e8f0);
    border-radius: 8px;
    overflow: hidden;
  }
  .tab-bar {
    display: flex;
    gap: 4px;
    border-bottom: 1px solid var(--color-border, #e2e8f0);
    padding: 8px;
    background: var(--color-bg-surface, #f8fafc);
  }
  .tab-body {
    padding: 16px;
  }
</style>
examples/login-form.gtx
gtx
<script type="ts">
import { signal } from '@framework/core';
import { createForm, validators } from '@framework/forms';

const loginForm = createForm({
  email:    ['', [validators.required(), validators.email()]],
  password: ['', [validators.required(), validators.minLength(8)]],
});

const errorMessage = signal<string | null>(null);

async function handleSubmit() {
  errorMessage.set(null);
  if (!loginForm.valid()) {
    loginForm.markAllTouched();
    return;
  }
  try {
    await loginForm.submit(async (values) => {
      const res = await fetch('/api/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(values),
      });
      if (!res.ok) throw new Error('Login failed');
    });
  } catch (e) {
    errorMessage.set(String(e));
  }
}
</script>

<template>
  <form [form]="loginForm" (submit.prevent)="handleSubmit()" class="login-form">
    <label>
      <span>Email</span>
      <input type="email" [field]="loginForm.email" autocomplete="email" />
    </label>
    @if (loginForm.email.touched() && loginForm.email.errors()) {
      <span class="error">{{ loginForm.email.errors()[0].message }}</span>
    }

    <label>
      <span>Password</span>
      <input type="password" [field]="loginForm.password" autocomplete="current-password" />
    </label>
    @if (loginForm.password.touched() && loginForm.password.errors()) {
      <span class="error">{{ loginForm.password.errors()[0].message }}</span>
    }

    @if (errorMessage()) {
      <p class="error">{{ errorMessage() }}</p>
    }

    <button type="submit" [disabled]="loginForm.submitting()">
      {{ loginForm.submitting() ? 'Signing in…' : 'Sign In' }}
    </button>
  </form>
</template>

<style>
  .login-form {
    display: flex;
    flex-direction: column;
    gap: 12px;
    max-width: 320px;
  }
  label { display: flex; flex-direction: column; gap: 4px; }
  input {
    padding: 8px 12px;
    border: 1px solid var(--color-border, #ddd);
    border-radius: 4px;
  }
  .error { color: var(--color-fg-error, #dc2626); font-size: 13px; }
  button {
    padding: 10px 16px;
    border-radius: 4px;
    background: var(--color-accent, #2563eb);
    color: white;
    border: none;
    cursor: pointer;
  }
  button[disabled] { opacity: 0.5; cursor: not-allowed; }
</style>

