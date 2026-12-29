# `.gtx` Routing & Full-Stack Navigation Specification

## 1. Overview & Architectural Goals

The `.gtx` router provides a **single explicit Go route tree DSL** (`router.Define`) that adapts seamlessly to any of the four supported application modes:
1. **REST / RPC API (`--mode=api`):** Compiles `router.Api(...)`, `router.Group(...)`, and middleware into a high-throughput Go HTTP/JSON server with automatic OpenAPI 3.1 generation.
2. **Frontend SPA (`--mode=spa`):** Compiles `router.Get(...)` and `router.Layout(...)` into a client-side TypeScript history router with automatic `esbuild` route code-splitting.
3. **Full-Stack MVC / SSR (`--mode=mvc`):** Unifies Go server-side rendering, parallel `load()` execution, progressive `POST` form actions, and hybrid client delta transitions.
4. **Native Mobile (`--mode=mobile`):** Compiles the exact same route tree into a native Android & iOS navigation stack (`StackNavigator` / `TabNavigator`) with deep-link URL matching (`myapp://users/42`).

### Core Design Principles
1. **Explicit Route Trees, Zero Magic Filenames:** Root route trees live in `apps/<app>/routes.go`, while domain features export composable route sub-trees from `packages/<feature>/routes.go`.
2. **Strict Separation of Components vs. Pages:**
   * `components/` holds reusable UI primitives whose kebab-case filenames automatically resolve to PascalCase tags (`tab-button.gtx` $\rightarrow$ `<TabButton>`), with optional `.web.gtx`, `.android.gtx`, and `.ios.gtx` platform overrides.
   * `pages/` holds route-bound views, layouts, and error boundaries mounted explicitly in `routes.go`.
3. **Enterprise Modularity:** Multiple apps (`apps/api`, `apps/web`, `apps/admin`, `apps/mobile`) in a single repository can mount shared `packages/<feature>/routes.go` sub-trees and shared domain models.

---

## 2. Enterprise Project Directory & Module Layout

```text
├── components/                    # Auto-registered UI components (<Tab>, <UserCard>)
│   └── ui/
│       ├── tab-button.gtx         # Universal default
│       ├── tab-button.android.gtx # Optional Android native override
│       └── tab-button.ios.gtx     # Optional iOS native override
├── pages/                         # Shared route-bound pages, layouts & error views
│   ├── root-layout.gtx
│   ├── root-error-page.gtx
│   └── home-page.gtx
├── packages/
│   └── users/                     # Self-contained enterprise feature module
│       ├── pages/
│       │   ├── user-layout.gtx
│       │   └── user-detail-page.gtx
│       ├── handlers.go            # Typed JSON/REST API endpoints
│       └── routes.go              # Composable feature route sub-tree
└── apps/
    ├── api/                       # Mode: api (Standalone REST/JSON microservice)
    │   ├── main.go
    │   └── routes.go
    ├── web/                       # Mode: mvc (Full-Stack SSR + Island Hydration)
    │   ├── main.go
    │   └── routes.go
    ├── portal/                    # Mode: spa (Client-only SPA)
    │   └── routes.go
    └── mobile/                    # Mode: mobile (Android + iOS native app)
        └── routes.go
```

---

## 3. Explicit Route Trees (`apps/<app>/routes.go` & `packages/<feature>/routes.go`)

### 3.1 Composable Feature Sub-Trees (`packages/<feature>/routes.go`)
Domain packages export reusable `router.Node` sub-trees containing both UI routes and REST API endpoints:

```go
// packages/users/routes.go
package users

import (
	"app/packages/users/pages"
	"framework/gtx/router"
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

### 3.2 App-Specific Route Trees (`apps/<app>/routes.go`)

#### Full-Stack MVC App (`apps/web/routes.go` — `--mode=mvc`)
```go
package main

import (
	"app/middleware"
	"app/packages/users"
	"app/pages"
	"framework/gtx/router"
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

#### Standalone REST API App (`apps/api/routes.go` — `--mode=api`)
```go
package main

import (
	"app/middleware"
	"app/packages/users"
	"framework/gtx/router"
)

var AppRoutes = router.Define(
	router.Group("/api/v1",
		router.Use(middleware.CORS, middleware.RateLimit, middleware.RequireBearerAuth),
		router.Mount(users.APIRoutes()),
	),
)
```

#### Native Mobile App (`apps/mobile/routes.go` — `--mode=mobile`)
```go
package main

import (
	"app/packages/users"
	"app/pages"
	"framework/gtx/router"
)

var AppRoutes = router.Define(
	router.MobileStack(
		router.Get("/", pages.HomePage),
		router.Mount(users.Routes()), // Maps /users/:id to native screen push + deep link
	),
)
```

### 3.3 Router DSL Reference

| Router Primitive | Pattern / Example | Supported Modes | Behavior |
| :--- | :--- | :--- | :--- |
| `router.Get(path, page, opts...)` | `"/users/:id"` | `mvc`, `spa`, `mobile` | Renders `.gtx` page on navigation/GET and runs its `load()` function. |
| `router.Post(path, handler)` | `pages.ProfilePage.Action` | `mvc` | Dispatches form `POST` submissions to the page's `action()` handler. |
| `router.Api(method, path, fn)` | `router.Api("POST", "/", Create)` | `api`, `mvc` | Registers a typed Go JSON/REST endpoint handler and OpenAPI schema. |
| `router.Group(prefix, nodes...)` | `router.Group("/admin", ...)` | All (`api`, `spa`, `mvc`, `mobile`) | Prefixes child routes and scopes middleware/layouts. |
| `router.Mount(node)` | `router.Mount(users.Routes())` | All (`api`, `spa`, `mvc`, `mobile`) | Attaches a composable `router.Node` sub-tree from `packages/<feature>/routes.go`. |
| `router.Layout(layoutPage, ...)` | `router.Layout(pages.RootLayout, ...)` | `mvc`, `spa`, `mobile` | Wraps matching child routes inside `layoutPage`'s `<yield />` outlet. |
| `router.MobileStack(...)` / `router.MobileTabs(...)` | `router.MobileTabs(...)` | `mobile` (degrades to `Layout` on Web) | Configures native Android/iOS stack navigation or bottom tab bar transitions. |
| `router.ErrorBoundary(errPage)` | `router.ErrorBoundary(pages.Err)` | `mvc`, `spa`, `mobile` | Catches `4xx`/`5xx` errors and runtime exceptions within the current group. |
| `router.Use(mw...)` | `router.Use(middleware.RequireAuth)` | All (`api`, `spa`, `mvc`, `mobile`) | Attaches route guards/middleware (Go HTTP middleware on server; client guards on SPA/Mobile). |

* **Supported Path Segments:** Static (`/about`), Named Parameter (`/users/:id`), Optional Parameter (`/blog/:page?`), and Wildcard Catch-All (`/docs/*slug`).

---

## 4. Route Parameters & Query Signals

Inside any page or layout `.gtx` file, the compiler provides reactive route primitives matching the universal `()` getter rule across Web and Mobile:

### Go `<script type="go">` Route Primitives
```html
<script type="go">
import (
	"framework/gtx"
	"framework/gtx/router"
)

var id = router.Param[string]("id")
var tab = router.Query[string]("tab", "overview")
var currentUrl = router.URL()
</script>
```

### TypeScript `<script type="typescript">` Route Primitives
```html
<script type="typescript">
import { param, query, routeUrl } from '@framework/router';

const id = param<string>('id');
const tab = query<string>('tab', 'overview');
const currentUrl = routeUrl();
</script>

<template>
  <h1>User #{{ id() }} — Active Tab: {{ tab() }}</h1>
</template>
```

* **Reactive Updates:** Navigating from `/app/users/1` to `/app/users/2` updates `id()` reactively in place without unmounting shared layouts (`RootLayout`, `UserLayout`).
* **Two-Way Query Sync:** `tab.set('billing')` updates `?tab=billing` via `history.pushState` on Web or active route state on Mobile.

---

## 5. Nested Layouts & `<yield />` Composition

Layout `.gtx` files project child route content using the standard single-`<yield />` rule from `gtx-template-spec.md`:

```html
<!-- packages/users/pages/user-layout.gtx -->
<script type="go">
import (
	"framework/gtx"
	"framework/gtx/router"
	"app/models"
)

var currentUser = gtx.Signal[*models.User](nil)

func load(ctx *router.Context) error {
	u, err := models.UserFromContext(ctx.Request().Context())
	if err != nil {
		return router.Redirect("/login", 302)
	}
	currentUser.Set(u)
	return nil
}
</script>

<template>
  <div class="user-shell">
    <UserSidebar [user]="currentUser()" />
    <main class="user-content">
      <yield />
    </main>
  </div>
</template>
```

* **Parallel Loader Execution:** In `mvc` mode, Go resolves the active layout chain (`RootLayout` $\rightarrow$ `UserLayout` $\rightarrow$ `UserDetailPage`) and executes all `load(ctx)` functions **concurrently** via structured goroutines before streaming HTML. In `spa` and `mobile` modes, client-side `load()` functions execute concurrently before transitioning screens.

---

## 6. Data Loaders, Form Actions & Typed REST APIs

### 6.1 Server/Client Loader (`func load`)
`load(ctx *router.Context) error` runs before rendering `<template>`. In `mvc` mode, any top-level `gtx.Signal` mutated during `load()` is automatically serialized into `<script type="application/gtx-state">` for client islands.

### 6.2 Server Actions (`func action` & Named Actions)
* **Default Action:** `func action(ctx *router.Context) error` handles `<form method="POST">` submissions mounted via `pages.UserDetailPage.Action`.
* **Named Actions:** Exported functions prefixed with `action` (e.g., `func actionUpdateEmail(ctx *router.Context) error`) are mounted via `pages.UserDetailPage.Action("updateEmail")`.

### 6.3 Typed REST API Endpoints (`router.Api`)
For `--mode=api` and hybrid `mvc` backends, `router.Api` handlers automatically bind and validate typed request structs and serialize JSON responses:

```go
// packages/users/handlers.go
package users

import (
	"net/http"
	"framework/gtx/router"
	"app/db"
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
* **Automatic Client SDK Generation:** During compilation, any `router.Api(...)` endpoint automatically generates typed TypeScript and Go client SDK functions (`api.users.createUser({ email, name })`) for immediate consumption by `spa`, `mvc`, and `mobile` apps.

---

## 7. Navigation, `<Link>`, and Transition Lifecycle

### 7.1 Built-In `<Link>` Component
`<Link>` renders an `<a>` element on Web (`mvc` / `spa`) and a pressable navigation trigger on Mobile (`mobile`):

```html
<Link href="/app/users/42" prefetch="hover" activeClass="nav-active">
  View User
</Link>
```

| Attribute | Values | Behavior |
| :--- | :--- | :--- |
| `href` | `string` | Target route path (or deep link path on Mobile). |
| `prefetch` | `"none" \| "hover" \| "viewport" \| "intent"` | Preloads route `esbuild` chunks and `load()` JSON state before navigation. |
| `replace` | `boolean` | Replaces current history/stack entry instead of pushing. |
| `activeClass` | `string` | Applied automatically when `href` matches the active route. |

### 7.2 Programmatic Navigation & Hybrid Delta Updates
* **Programmatic Navigation:** `navigate('/app/dashboard', { replace: true })` (Web & Mobile).
* **Navigation Guards:** `onBeforeNavigate((to, from, cancel) => { ... })` intercepts transitions (e.g., prompting when a `createForm()` instance has `dirty() === true`).
* **Hybrid Delta Protocol (`mvc` mode):**
  1. **State Delta (`Accept: application/vnd.gtx-data+json`):** Fetches only serialized `load()` state and patches client signals in place.
  2. **Fragment Swap (`Accept: text/vnd.gtx-fragment+html`):** Streams only changed `<yield />` HTML fragments when navigating into `server:only` subtrees.

---

## 8. Error Boundaries & Render Modes

### 8.1 Error Boundary Pages
Any `.gtx` view registered with `router.ErrorBoundary(pages.RootErrorPage)` receives the active route error via `router.Error()` (`.Status()`, `.Message()`, `.Code()`).

### 8.2 Route-Level Render & Caching Config
Render modes (`SSR`, `Prerender`, `HybridISR`) are attached explicitly in `routes.go` via `router.WithConfig(...)`:

```go
router.Get("/blog/:slug", blogpages.PostPage, router.WithConfig(router.Config{
	RenderMode: router.HybridISR, // SSR (default) | Prerender | HybridISR
	Revalidate: 60,               // Seconds for ISR cache-control headers
}))
```