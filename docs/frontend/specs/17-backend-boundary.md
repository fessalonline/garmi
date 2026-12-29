# 17 — Backend Boundary

> **Status: design proposal** — see [`../README.md`](../README.md).

The following decisions are **deferred** to the backend round.

## Deferred topics

1. **`routes.go` DSL final shape** — the DSL is sketched (`router.Define`, `router.Get`, `router.Layout`, `router.Group`, `router.Api`, `router.Mount`, `router.Use`, `router.ErrorBoundary`, `router.WithConfig`, `router.MobileStack`, `router.MobileTabs`). Need to lock:
   - Middleware composition semantics
   - Route guards
   - Redirect/error handling
   - Route diagnostics beyond `GTX110` (page not found)

2. **`load()` server semantics** — where it lives, how it's registered, lifecycle
3. **`action()` server semantics** — form POST handling, content negotiation, response shapes
4. **Hybrid delta protocol** — `Accept: application/vnd.gtx-data+json` / `text/vnd.gtx-fragment+html` — fragment selection, delta shape, versioning
5. **Streaming SSR** — out-of-order streaming, suspense boundaries, error boundaries
6. **OpenAPI 3.1 generation** — schema derivation from Go types, validation tags, response schemas
7. **Typed SDK generation** — Go, TypeScript clients for every `router.Api` endpoint
8. **Middleware composition** — order, context propagation, guards, cancellation
9. **Server state serialization contract** — which types serialize, `gtx.NoSerialize`, hydration order
10. **API mode boundary** — how `.gtx` page in mvc calls an API handler (`fetch` vs. action dispatch)
11. **Database conventions** — `lib/db/*.go` shape, interaction with signals
12. **Authentication / sessions** — `ctx.Session()`, `RequireAuth` middleware semantics
13. **Mobile packaging details** — Android Gradle, iOS Xcode, code signing
    - **TypeScript components on mobile** — run them in an embedded QuickJS/JavaScriptCore binding, or transpile them to Go reactive graphs when they use only pure signal primitives (see [14-cli-and-pipeline.md](14-cli-and-pipeline.md) Stage 4). Embedding a JS engine conflicts with the reasoning of D-009, so this needs a decision.
14. **Testing framework** — Go `testing` for Go, Playwright for client, end-to-end harness
