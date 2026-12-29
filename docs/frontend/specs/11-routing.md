# 11 — Routing & Full-Stack Navigation

> **Status: design proposal** — see [`../README.md`](../README.md).

## 1. Overview

`.gtx` uses explicit route trees defined in `routes.go` rather than file-system routing conventions (D-012). One Go route tree DSL (`router.Define`) adapts to all four modes:

1. **REST / RPC API (`--mode=api`):** compiles `router.Api(...)`, `router.Group(...)` and middleware into a Go HTTP/JSON server with automatic OpenAPI 3.1 generation.
2. **Frontend SPA (`--mode=spa`):** compiles `router.Get(...)` and `router.Layout(...)` into a client-side history router with automatic esbuild route code-splitting.
3. **Full-stack MVC / SSR (`--mode=mvc`):** unifies Go server-side rendering, parallel `load()` execution, progressive `POST` form actions, and hybrid client delta transitions.
4. **Native mobile (`--mode=mobile`):** compiles the same route tree into a native Android/iOS navigation stack (`StackNavigator` / `TabNavigator`) with deep-link URL matching (`myapp://users/42`).

### Design principles

1. **Explicit route trees, zero magic filenames.** Root route trees live in `apps/<app>/routes.go`; features export composable sub-trees from `packages/<feature>/routes.go`.
2. **Components and pages are separate.**
   - `components/` holds reusable UI whose kebab-case filenames resolve to PascalCase tags (`tab-button.gtx` → `<TabButton>`), with optional `.web.gtx`, `.android.gtx` and `.ios.gtx` overrides.
   - `pages/` holds route-bound views, layouts and error boundaries, mounted explicitly in `routes.go`.
3. **Enterprise modularity.** Several apps (`apps/api`, `apps/web`, `apps/admin`, `apps/mobile`) in one repository mount shared `packages/<feature>/routes.go` sub-trees and shared domain types.

The Go router package is `github.com/fessalonline/garmi/pkg/gtx/router`; the TypeScript one is `@garmi/router`. The directory layout is in [15-project-structure.md](15-project-structure.md).

## 2. Route trees

### 2.1 Feature sub-trees (`packages/<feature>/routes.go`)

Feature packages export reusable `router.Node` sub-trees containing UI routes and REST endpoints:

```go
// packages/users/routes.go
package users

import (
	"github.com/fessalonline/garmi/pkg/gtx/router"
	"myapp/packages/users/pages"
)

func Routes() router.Node {
	return router.Group("/users",
		router.Layout(pages.UserLayout,
			router.ErrorBoundary(pages.UserErrorPage),
			router.Get("/", pages.UserListPage),
			router.Get("/:id", pages.UserDetailPage),
			router.Post("/:id", pages.UserDetailPage.Action),
			router.Post("/:id/update-email", pages.UserDetailPage.Action("updateEmail")),
		),
	)
}

func APIRoutes() router.Node {
	return router.Group("/users",
		router.Api("GET", "/", ListUsersJSON),
		router.Api("POST", "/", CreateUserJSON),
		router.Api("GET", "/:id", GetUserJSON),
	)
}
```

### 2.2 App route trees (`apps/<app>/routes.go`)

#### Full-stack MVC app (`apps/web/routes.go`, `--mode=mvc`)

```go
package main

import (
	"github.com/fessalonline/garmi/pkg/gtx/router"
	"myapp/middleware"
	"myapp/packages/users"
	"myapp/pages"
)

var AppRoutes = router.Define(
	router.Layout(pages.RootLayout,
		router.ErrorBoundary(pages.RootErrorPage),
		router.Get("/", pages.HomePage),
		router.Get("/pricing", pages.PricingPage, router.WithConfig(router.Config{
			RenderMode: router.Prerender,
		})),
		router.Group("/app",
			router.Use(middleware.RequireAuth),
			router.Get("/dashboard", pages.DashboardPage),
			router.Mount(users.Routes()),
		),
	),
	router.Group("/api/v1",
		router.Use(middleware.RateLimit),
		router.Mount(users.APIRoutes()),
	),
)
```

#### Standalone REST API app (`apps/api/routes.go`, `--mode=api`)

```go
package main

import (
	"github.com/fessalonline/garmi/pkg/gtx/router"
	"myapp/middleware"
	"myapp/packages/users"
)

var AppRoutes = router.Define(
	router.Group("/api/v1",
		router.Use(middleware.CORS, middleware.RateLimit, middleware.RequireBearerAuth),
		router.Mount(users.APIRoutes()),
	),
)
```

#### Native mobile app (`apps/mobile/routes.go`, `--mode=mobile`)

```go
package main

import (
	"github.com/fessalonline/garmi/pkg/gtx/router"
	"myapp/packages/users"
	"myapp/pages"
)

var AppRoutes = router.Define(
	router.MobileStack(
		router.Get("/", pages.HomePage),
		router.Mount(users.Routes()), // /users/:id becomes a native screen push + deep link
	),
)
```

### 2.3 DSL reference

| Primitive | Example | Modes | Behavior |
|---|---|---|---|
| `router.Define(nodes...)` | `var AppRoutes = router.Define(...)` | All | Builds the app's root router |
| `router.Get(path, page, opts...)` | `"/users/:id"` | `mvc`, `spa`, `mobile` | Renders the `.gtx` page on navigation/GET and runs its `load()` |
| `router.Post(path, action)` | `pages.ProfilePage.Action` | `mvc` | Dispatches form `POST` submissions to the page's `action()` |
| `router.Api(method, path, fn)` | `router.Api("POST", "/", Create)` | `api`, `mvc` | Registers a typed Go JSON/REST handler and its OpenAPI schema |
| `router.Group(prefix, nodes...)` | `router.Group("/admin", ...)` | All | Prefixes child routes and scopes middleware/layouts |
| `router.Mount(node)` | `router.Mount(users.Routes())` | All | Attaches a `router.Node` sub-tree from `packages/<feature>/routes.go` |
| `router.Layout(layoutPage, nodes...)` | `router.Layout(pages.RootLayout, ...)` | `mvc`, `spa`, `mobile` | Wraps child routes in the layout's `<yield />` outlet |
| `router.MobileStack(...)` / `router.MobileTabs(...)` | `router.MobileTabs(...)` | `mobile` (degrades to `Layout` on Web) | Native stack navigation or bottom tab bar |
| `router.ErrorBoundary(errPage)` | `router.ErrorBoundary(pages.Err)` | `mvc`, `spa`, `mobile` | Catches `4xx`/`5xx` errors and runtime exceptions in the current group |
| `router.Use(mw...)` | `router.Use(middleware.RequireAuth)` | All | Attaches guards/middleware (Go HTTP middleware on the server; client guards on SPA/mobile) |
| `router.WithConfig(cfg)` | `router.WithConfig(router.Config{...})` | `mvc`, `spa` | Per-route render mode and caching (§7.2) |

**Path segments:** static (`/about`), named parameter (`/users/:id`), optional parameter (`/blog/:page?`), wildcard catch-all (`/docs/*slug`).

## 3. Route parameters and query signals

Every page or layout gets reactive route primitives. They follow the explicit-read rule (D-004): `()` in TypeScript, `.Get()` in Go.

### Go

```gtx
<script type="go">
import "github.com/fessalonline/garmi/pkg/gtx/router"

var id = router.Param[string]("id")
var tab = router.Query[string]("tab", "overview")
var currentUrl = router.URL()
</script>

<template>
  <h1>User #{{ id.Get() }} — Active tab: {{ tab.Get() }}</h1>
</template>
```

### TypeScript

```gtx
<script type="ts">
import { param, query, routeUrl } from '@garmi/router';

const id = param<string>('id');
const tab = query<string>('tab', 'overview');
const currentUrl = routeUrl();
</script>

<template>
  <h1>User #{{ id() }} — Active tab: {{ tab() }}</h1>
</template>
```

- **Reactive updates:** navigating from `/app/users/1` to `/app/users/2` updates `id` in place without unmounting shared layouts (`RootLayout`, `UserLayout`).
- **Two-way query sync:** `tab.set('billing')` (`tab.Set("billing")` in Go) updates `?tab=billing` via `history.pushState` on Web, or the active route state on mobile.

## 4. Nested layouts and `<yield />`

Layouts project child route content through a single `<yield />` ([05-yield-and-composition.md](05-yield-and-composition.md)):

```gtx
<!-- packages/users/pages/user-layout.gtx -->
<script type="go">
import (
	"github.com/fessalonline/garmi/pkg/gtx"
	"github.com/fessalonline/garmi/pkg/gtx/router"
	"myapp/lib/types"
)

var currentUser = gtx.Signal[*types.User](nil)

func load(ctx *router.Context) error {
	u, err := types.UserFromContext(ctx.Request().Context())
	if err != nil {
		return router.Redirect("/login", 302)
	}
	currentUser.Set(u)
	return nil
}
</script>

<template>
  <div class="user-shell">
    <UserSidebar [user]="currentUser.Get()" />
    <main class="user-content">
      <yield />
    </main>
  </div>
</template>
```

**Parallel loaders:** in `mvc` mode, Go resolves the active layout chain (`RootLayout` → `UserLayout` → `UserDetailPage`) and runs every `load(ctx)` concurrently before streaming HTML. In `spa` and `mobile`, client-side `load()` functions run concurrently before the screen transitions.

## 5. Loaders, actions and REST APIs

`load` and `action` are page-level functions resolved by the router. They are not component primitives (R10 in [01-philosophy-and-rules.md](01-philosophy-and-rules.md)); their final semantics are listed in [17-backend-boundary.md](17-backend-boundary.md).

### 5.1 Loader (`func load`)

`func load(ctx *router.Context) error` runs before `<template>` renders. In `mvc` mode, every top-level `gtx.Signal` mutated during `load()` is serialized into `<script type="application/gtx-state">` for client islands ([07-ssr-and-hydration.md](07-ssr-and-hydration.md)).

### 5.2 Actions (`func action` and named actions)

- **Default action:** `func action(ctx *router.Context) error` handles `<form method="POST">` submissions, mounted with `pages.UserDetailPage.Action`.
- **Named actions:** functions named `action<Name>` (`func actionUpdateEmail(ctx *router.Context) error`) are mounted with `pages.UserDetailPage.Action("updateEmail")`.

### 5.3 Typed REST endpoints (`router.Api`)

For `--mode=api` and `mvc` backends, `router.Api` handlers bind and validate typed request structs and serialize JSON responses:

```go
// packages/users/handlers.go
package users

import (
	"net/http"

	"github.com/fessalonline/garmi/pkg/gtx/router"
	"myapp/lib/db"
)

type CreateUserInput struct {
	Email string `json:"email" validate:"required,email"`
	Name  string `json:"name" validate:"required,min=2"`
}

func CreateUserJSON(ctx *router.Context, body CreateUserInput) error {
	user, err := db.CreateUser(ctx.Request().Context(), body.Email, body.Name)
	if err != nil {
		return err
	}
	return ctx.JSON(http.StatusCreated, user)
}
```

**Client SDK generation:** every `router.Api(...)` endpoint generates typed TypeScript and Go client functions (`api.users.createUser({ email, name })`) for `spa`, `mvc` and `mobile` apps ([14-cli-and-pipeline.md](14-cli-and-pipeline.md), Stage 2).

## 6. Navigation

### 6.1 `<Link>`

`<Link>` renders an `<a>` on Web (`mvc`, `spa`) and a pressable navigation trigger on mobile:

```html
<Link href="/app/users/42" prefetch="hover" activeClass="nav-active">
  View user
</Link>
```

| Attribute | Values | Behavior |
|---|---|---|
| `href` | `string` | Target route path (deep-link path on mobile) |
| `prefetch` | `"none" \| "hover" \| "viewport" \| "intent"` | Preloads the route's esbuild chunks and `load()` state before navigation |
| `replace` | `boolean` | Replaces the current history/stack entry instead of pushing |
| `activeClass` | `string` | Applied when `href` matches the active route |

### 6.2 Programmatic navigation and guards

- **Navigate:** `navigate('/app/dashboard', { replace: true })` in TS; `router.Navigate("/app/dashboard", router.NavigateOptions{Replace: true})` in Go. Works on Web and mobile.
- **Guards:** `onBeforeNavigate((to, from, cancel) => { ... })` intercepts transitions — for example to confirm leaving while a `createForm()` instance is `dirty()`.

### 6.3 Hybrid delta protocol (`mvc` mode)

1. **State delta** (`Accept: application/vnd.gtx-data+json`): fetches only the serialized `load()` state and patches client signals in place.
2. **Fragment swap** (`Accept: text/vnd.gtx-fragment+html`): streams only the changed `<yield />` HTML fragments when navigating into `server:only` subtrees.

The wire format is deferred ([17-backend-boundary.md](17-backend-boundary.md), item 4).

## 7. Error boundaries and render modes

### 7.1 Error boundary pages

A page registered with `router.ErrorBoundary(pages.RootErrorPage)` reads the active route error with `router.Error()` (`.Status()`, `.Message()`, `.Code()`).

### 7.2 Render and caching config

Render modes (`SSR`, `Prerender`, `HybridISR`) are attached in `routes.go` with `router.WithConfig(...)`:

```go
router.Get("/blog/:slug", blogpages.PostPage, router.WithConfig(router.Config{
	RenderMode: router.HybridISR, // SSR (default) | Prerender | HybridISR
	Revalidate: 60,               // seconds, for ISR cache-control headers
}))
```

A page's `<meta>` block (`prerender`, `revalidate`, `cache`) sets the same options per page ([02-file-format.md](02-file-format.md)).

## 8. Diagnostics

A route that names a missing page component is `GTX110` (reported during manifest and build validation). Other route validation codes are deferred with the DSL's final shape ([17-backend-boundary.md](17-backend-boundary.md), item 1).
