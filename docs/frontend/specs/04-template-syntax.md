# 04 — Template Syntax

> **Status: design proposal** — see [`../README.md`](../README.md).

## Interpolation

```html
{{ user.name() }}
{{ count() }}
{{ formatDate(createdAt()) }}
```

- `{{ expr }}` evaluates a TS/Go expression in the component's scope.
- Signals, inputs, and computeds require explicit reads (`()` in TS, `.Get()` in Go; `GTX104`).
- Output is XSS-escaped on Web and rendered as text on Mobile.
- `{{ expr }}` must be pure — side effects are `GTX-TPL-042` (warning).

## Bindings

| Syntax | Direction | Purpose |
|---|---|---|
| `attr="literal"` | Static | Literal string attribute |
| `[prop]="expr"` | Parent → Child | Typed value for input or DOM property |
| `[class.x]="expr"` | — | Class toggle |
| `[style.x]="expr"` | — | Style |
| `[attr.x]="expr"` | — | Attribute |
| `(event)="handler"` | Child → Parent | DOM or output event |
| `(event)="handler($event)"` | — | With payload |
| `(event.mod)="handler"` | — | Modifier |
| `[(prop)]="sig"` | Two-way | Desugars to `[prop]="sig()"` + `(propChange)="sig.set($event)"` (`GTX104` exception; non-signal is `GTX203`) |

### Event modifiers

`.prevent`, `.stop`, `.once`, `.self`, `.passive`, and key modifiers `.enter`, `.escape`, `.tab`, `.space`, `.up`, `.down`, `.left`, `.right`.

Events cover DOM events, native gestures on mobile (`(press)`), and component `output()` emitters.

## Control flow

### `@if` / `@else if` / `@else`

```html
@if (status() === 'loading') {
  <Spinner />
} @else if (status() === 'error') {
  <ErrorBanner [message]="errorMessage()" />
} @else {
  <MainContent />
}
```

### `@for` / `@empty`

`track` is **mandatory** (`GTX106`). `$index` and `$count` are provided.

```html
@for (item of items(); track item.id) {
  <li>{{ $index + 1 }} / {{ $count }}: {{ item.name }}</li>
} @empty {
  <li>No items found.</li>
}
```

### `@switch`

```html
@switch (role()) {
  @case ('admin') { <AdminBadge /> }
  @case ('editor') { <EditorBadge /> }
  @default { <ViewerBadge /> }
}
```

### `@let`

Local template binding, scoped to the current block:

```html
@let total = items().reduce((s, i) => s + i.price, 0);
<p>Total: {{ total }}</p>
```

### `@defer`

```html
@defer (on viewport; prefetch on idle) {
  <HeavyChart [data]="series()" />
} @placeholder (minimum 200ms) {
  <div class="skeleton">Chart will load when visible</div>
} @loading (after 100ms; minimum 300ms) {
  <Spinner />
} @error {
  <p>Failed to load analytics module.</p>
}
```

Triggers: `on viewport`, `on interaction`, `on idle`, `on hover`, `on timer(500ms)`, `when condition()`.

`@defer` splits the block into its own bundle on Web (an esbuild chunk) and defers the native view mount on mobile.

## Component usage

```html
<Card [user]="currentUser()" (selected)="onSelect($event)" />
```

- Tag name matches the component name in PascalCase. Kebab-case in templates is `GTX-TPL-020`.
- Self-closing (`<Card />`) and paired (`<Card>...</Card>`) are both valid.
- All required inputs must be provided (`GTX107`).
- `<Link>` is the built-in navigation component; see [11-routing.md](11-routing.md).

## HTML vs. cross-platform UI primitives (`@garmi/ui`)

- **Web-only projects (`--mode=spa`, `--mode=mvc`):** use standard semantic HTML (`<div>`, `<section>`, `<button>`, `<input>`, `<form>`) or `@garmi/ui`.
- **Cross-platform Web + Mobile (`--mode=mobile` or shared UI packages):** use `@garmi/ui` primitives — `<View>`, `<Text>`, `<Button>`, `<TextInput>`, `<ScrollView>`, `<Image>` — which compile to semantic, accessible HTML/CSS on Web and to native Android/iOS views on mobile from one `.gtx` file.
- Raw web-only tags in `--mode=mobile` without a `.android.gtx` / `.ios.gtx` override are `GTX111`.

```html
<View class="card">
  <Text class="heading">{{ title() }}</Text>
  <Button (press)="increment()" (click)="increment()">
    <Text>+{{ step() }}</Text>
  </Button>
</View>
```

## Template expressions

- Method calls: `(click)="increment()"` — with parens for arguments, `(click)="toggle"` — without parens for zero-arg references.
- Identifiers use the exact casing declared in `<script>` (`GTX202`).
- Function calls in `{{ }}`: `{{ formatDate(createdAt()) }}`.
- Ternary, logical operators, arithmetic, comparison all work: `{{ isError() ? 'red' : 'blue' }}`.
- No statements — `{{ if (x) ... }}` is invalid.

## Anti-patterns

| Wrong | Right |
|---|---|
| `{{ user().name }}` when `user` is input | `{{ user.name() }}` if `user` is object signal, else `{{ user.name }}` |
| `{{ count }}` (missing `()`) | `{{ count() }}` |
| `<user-card>` | `<UserCard>` |
| `<div *ngIf="x">` | `@if (x()) { <div></div> }` |
| `v-if="x"` | `@if (x()) { }` |
| `<button onClick={fn}>` | `<button (click)="fn()">` |
| `@for (x of items())` | `@for (x of items(); track x.id)` |
