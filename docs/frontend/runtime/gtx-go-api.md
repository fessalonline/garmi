# `pkg/gtx` — Go API

> **Status: design proposal** — see [`../README.md`](../README.md).

The Go API used in `<script type="go">` and, in `mvc` / `spa`, for SSR. It mirrors the JS runtime ([gtx-runtime-api.md](gtx-runtime-api.md), D-015): the Go→JS transpiler lowers these calls to the equivalent runtime calls for the client, and on the server they run as Go and write HTML directly.

## Imports

```go
import (
  "github.com/fessalonline/garmi/pkg/gtx"         // reactivity, components, context, fetch
  "github.com/fessalonline/garmi/pkg/gtx/router"  // route signals, navigation, loaders, actions, APIs
  "github.com/fessalonline/garmi/pkg/gtx/dom"     // DOM helpers
  "github.com/fessalonline/garmi/pkg/gtx/format"  // formatting
  "github.com/fessalonline/garmi/pkg/gtx/forms"   // forms
)
```

## 1. Reactivity

### Signals

- `func Signal[T any](init T) *SignalState[T]`
- `func (s *SignalState[T]) Get() T`
- `func (s *SignalState[T]) Set(v T)`
- `func (s *SignalState[T]) Update(fn func(T) T)`
- `func (s *SignalState[T]) Peek() T`
- `func (s *SignalState[T]) Subscribe(fn func(T)) Unsubscribe`

### Computed

- `func Computed[T any](fn func() T) ComputedState[T]`
- `func (c ComputedState[T]) Get() T`
- `func (c ComputedState[T]) Peek() T`

### Effects and tracking

- `func Effect(fn func()) Unsubscribe`
- `func Batch(fn func())`
- `func Untrack[T any](fn func() T) T`
- `type Unsubscribe func()`

### Serialization control

- `func NoSerialize[T any](s *SignalState[T]) *SignalState[T]` — excludes a signal from SSR state serialization ([07-ssr-and-hydration.md](../specs/07-ssr-and-hydration.md)).

## 2. Component primitives

### Inputs and outputs

- `func Input[T any](defaultValue ...T) InputSignal[T]`
- `func InputRequired[T any]() InputSignal[T]`
- `func (i InputSignal[T]) Get() T` — read-only inside the component (writes are `GTX-GO-010`)
- `func (i InputSignal[T]) Peek() T`
- `func (i InputSignal[T]) IsSet() bool`
- `func Output[T any]() OutputEmitter[T]`
- `func (o OutputEmitter[T]) Emit(v T)`

### View children

- `type ViewChild[T any] struct { /* ... */ }`
- `func (v *ViewChild[T]) Get() T`
- `func (v *ViewChild[T]) IsSet() bool`

### Resources

- `func Resource[S, T any](source func() S, loader func(S, ResourceContext) (T, error)) *ResourceState[T]`
- `func (r *ResourceState[T]) Value() T`
- `func (r *ResourceState[T]) Loading() bool`
- `func (r *ResourceState[T]) Error() error`
- `func (r *ResourceState[T]) Status() ResourceStatus`
- `func (r *ResourceState[T]) Reload()`
- `func (r *ResourceState[T]) Mutate(v T)`

```go
type ResourceStatus int

const (
  ResourceIdle ResourceStatus = iota
  ResourceLoading
  ResourceSuccess
  ResourceError
)
```

`ResourceContext` carries the cancellation of the previous load when the source changes.

### Context

- `type ContextKey[T any] struct{ name string }`
- `func CreateContext[T any](name string) ContextKey[T]`
- `func Provide[T any](key ContextKey[T], value T)`
- `func Inject[T any](key ContextKey[T]) T`

## 3. Lifecycle (D-014)

Declared as top-level functions:

- `func initComponent()` — before render on SSR, client and mobile; maps to `gtx.onInit` on the client.
- `func mounted()` — after mount on client and mobile; maps to `gtx.onMount`.
- `func destroy()` — on cleanup on client and mobile; maps to `gtx.onUnmount`.

Registration from code, for cleanup next to the resource it frees:

- `func OnMount(fn func())`
- `func OnUnmount(fn func())`

## 4. Router (`pkg/gtx/router`)

### Route signals

- `func Param[T any](name string) *gtx.SignalState[T]`
- `func Query[T any](name string, def T) *gtx.SignalState[T]` — writable; `Set` updates the URL query
- `func URL() *gtx.SignalState[string]`
- `func Error() RouteError` — in error-boundary pages; `RouteError` has `Status()`, `Message()`, `Code()`

### Navigation

- `func Navigate(path string, opts NavigateOptions)` — `NavigateOptions{Replace bool, State any}`
- `func Redirect(path string, status int) error` — return it from `load` or `action`

### Loaders, actions and APIs

- `type Context struct { /* ... */ }` — `Request() *http.Request`, `JSON(status int, v any) error`
- `func load(ctx *router.Context) error`, `func action(ctx *router.Context) error`, `func action<Name>(ctx *router.Context) error` — page-level functions ([11-routing.md](../specs/11-routing.md#5-loaders-actions-and-rest-apis))
- `router.Api` handlers: `func(ctx *router.Context, body In) error`

The route-tree DSL (`Define`, `Get`, `Post`, `Api`, `Group`, `Mount`, `Layout`, `Use`, `ErrorBoundary`, `WithConfig`, `MobileStack`, `MobileTabs`) is in [11-routing.md](../specs/11-routing.md#23-dsl-reference).

## 5. Forms (`pkg/gtx/forms`)

Mirrors `@garmi/forms` for Go components:

- `func CreateForm(fields map[string]FieldConfig) *FormGroup`
- `func NewField[T any](initial T, validators ...Validator[T]) FieldConfig`
- `func (f *FormGroup) Valid() bool`
- `func (f *FormGroup) Dirty() bool`
- `func (f *FormGroup) Touched() bool`
- `func (f *FormGroup) Submitting() bool`
- `func (f *FormGroup) Value() map[string]any`
- `func (f *FormGroup) Reset()`
- `func (c *FormControl[T]) Get() T` / `Set(v T)` / `Valid() bool` / `Dirty() bool` / `Touched() bool` / `HasError(code string) bool`

## 6. Fetch helpers

- `func FetchJSON[T any](url string) (T, error)`
- `func FetchText(url string) (string, error)`
- `func FetchBytes(url string) ([]byte, error)`
- `func PostJSON[T any](url string, body any) (T, error)`
- `func PutJSON[T any](url string, body any) (T, error)`
- `func DeleteJSON(url string) error`
- `func WebSocket(url string) (*Conn, error)`

## 7. DOM helpers (`pkg/gtx/dom`)

```go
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
func (e *Element) AddEventListener(event string, fn func(*Event)) gtx.Unsubscribe

func Focus(e *Element)
func ScrollIntoView(e *Element, opts *ScrollOpts)
func OnKey(key string, fn func(*KeyboardEvent)) gtx.Unsubscribe
func OnResize(e *Element, fn func(DOMRect)) gtx.Unsubscribe
func OnIntersection(e *Element, fn func(*IntersectionEntry), opts *IntersectionOpts) gtx.Unsubscribe
func OnClickOutside(e *Element, fn func()) gtx.Unsubscribe
func Query(selector string, root *Element) *Element
func QueryAll(selector string, root *Element) []*Element
```

## 8. Formatting (`pkg/gtx/format`)

```go
func Date(t time.Time, style DateStyle, locale string) string
func Number(n float64, style NumberStyle, locale string) string
func Relative(t time.Time, locale string) string
func Bytes(n int64) string
```

## 9. Platform utilities

- `func IsWeb() bool`
- `func IsAndroid() bool`
- `func IsiOS() bool`

## 10. Serializability

Values held in `Signal`, `Input` and `Computed` must be serializable for SSR state transfer and the Go→JS transpiler: primitives, maps with string keys, slices, and structs with exported fields. Channels, functions and cyclic pointers are not. The exact contract and its diagnostics are deferred ([17-backend-boundary.md](../specs/17-backend-boundary.md), item 9).

## See also

- Method mapping (Go ↔ JS): [gtx-runtime-api.md](gtx-runtime-api.md#method-mapping-go--js)
- Transpiler subset: [08-go-to-js-transpiler.md](../specs/08-go-to-js-transpiler.md)
