# 07 — SSR and Hydration

> **Status: design proposal** — see [`../README.md`](../README.md).

## Availability

| Mode | SSR default | SSR opt-out | Client hydration |
|---|---|---|---|
| `api` | ❌ no UI | — | — |
| `spa` | ✅ Go pages | `--no-ssr` flag | ✅ |
| `mvc` | ✅ Go pages | per-route config | ✅ |
| `mobile` | ❌ native | — | Native |

**SSR is available only for Go-scripted pages.** TS-scripted pages are `client:only` by default. Go layouts can SSR the shell for TS pages.

Rationale: SSR requires running component logic on the server. `.gtx` has no Node.js and no embedded JS engine, so only Go script can execute server-side without adding a slow JS runtime.

## Hydration directives

Applied per-component-usage in templates:

```gtx
<Tabs [defaultTab]="'profile'" client:idle>
  ...
</Tabs>
```

| Directive | Behavior |
|---|---|
| (none) | SSR + hydrate immediately (Go components); TS components fall back to `client:only` |
| `client:idle` | SSR + hydrate on `requestIdleCallback` |
| `client:visible` | SSR + hydrate on `IntersectionObserver` |
| `client:interaction` | SSR + hydrate on first pointer / focus / keydown |
| `client:only` | No SSR; client renders |
| `server:only` | SSR; no hydration, zero client JS |

TS-scripted components default to `client:only`. `server:only` on a TS component is `GTX213`.

During SSR, a component with a `client:*` directive is wrapped in a `<gtx-island>` element that carries its `data-gtx-id`, and its island chunk is emitted separately by esbuild ([14-cli-and-pipeline.md](14-cli-and-pipeline.md)).

## State serialization

Go pages emit serialized state during SSR:

```html
<script type="application/gtx-state" data-gtx-id="c0">
{"active":"s:profile","count":"n:5","open":"b:false"}
</script>
```

### Format

- `data-gtx-id` — stable per-render identifier (component identity + position)
- Signal values use a type prefix:
  - `s:<string>` — string
  - `n:<number>` — number
  - `b:true` / `b:false` — boolean
  - `j:<json>` — JSON
  - `null` — null
- Resource state: `{value, error, status}` — client does not refetch when `status === 'success'`
- `gtx.NoSerialize(sig)` excludes a signal from serialization
- Serialized state covers active `signal()`, `resource()` and `provide()` values, and every top-level signal mutated during a route `load()` ([11-routing.md](11-routing.md))

## Hydration behavior

When the client island hydrates:

1. Reads `<script type="application/gtx-state">` for its `data-gtx-id`
2. Initializes each signal from serialized state (does not re-run initial value factory)
3. Initializes each resource from serialized state (does not trigger fetch if `status === 'success'`)
4. `initComponent()` / `init()` runs — but resources already initialized are skipped
5. `mounted()` runs
6. Hydration completes without duplicate network requests

## Progressive forms

In `mvc` mode with a Go page handler, `[form]` emits `method="POST"` and `name` attributes so forms submit natively before JS hydrates. See `12-forms.md`.

## Streaming SSR

Go pages stream HTML in order:

1. Layout shell first (with `data-gtx-id` placeholders)
2. Each leaf page streams when its route `load()` completes
3. State serialization `<script>` tags emit alongside their component's HTML
4. `@defer` blocks emit their `@placeholder` immediately and stream their content when the deferred chunk loads

Out-of-order streaming (like React 18 Suspense) is deferred to v2.

## Hybrid delta navigation (`mvc` mode)

For client-side navigation within an `mvc` app:

- **State delta** (`Accept: application/vnd.gtx-data+json`) — fetches only serialized route `load()` state and patches client signals
- **Fragment swap** (`Accept: text/vnd.gtx-fragment+html`) — streams only changed `<yield />` fragments when navigating into `server:only` subtrees

Full protocol details are in `17-backend-boundary.md` and deferred to the backend round.

## Diagnostics

| Code | Meaning |
|---|---|
| `GTX213` | `server:only` on TS component |
| `GTX214` | `client:only` on server-required page |
| `GTX215` | Conflicting hydration directives |
