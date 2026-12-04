# Garmi — Architecture and Engineering Handbook

> Working name: **Project Algebra**. Product name: **Garmi**. Module path: `github.com/fessalonline/garmi`.
> This handbook is the source of truth for architecture. `AGENTS.md` and `CLAUDE.md` are
> operational summaries of it; if they ever disagree with this file, this file wins and the
> others are bugs.

---

## 1. Vision and positioning

Garmi is a **Go-native full-stack web framework** and a **Go-native monorepo CLI** (`garmi`).

- **Backend** borrows proven *structure* from NestJS (modules, providers, exports), .NET
  (controllers and minimal APIs) and Spring Boot (explicit configuration) — but none of their
  *runtime magic*: no decorators, no reflection-based injection, no proxy transactions.
- **Frontend** borrows *ideas* from Angular (signals, file-system routing), Vue (single-file
  co-location) and Next.js (SSR, islands) — **without any JavaScript frontend framework**.
  Pages are `.gox` files rendered server-side by Go; interactivity comes from Go/TinyGo
  islands compiled to WebAssembly.
- **Monorepo tooling** offers the Nx feature set (project graph, affected, content-addressed
  cache, generators, executors, plugins) implemented in Go, with `go.work` as the source of
  truth for module membership.
- **AI integration is first-class**: a single manifest (`garmi-ai.yaml`) provisions skills,
  agents, rules and an MCP server for Claude Code, Cursor, Copilot and Codex.

Positioning in one line: *"Nest-shaped modules, Next-shaped pages, Nx-shaped workspace — all
compiled Go, all explicit."*

---

## 2. Architecture overview

```
┌──────────────────────────────────────────────────────────────────────────┐
│  garmi CLI (stdlib)                                                      │
│  new · generate · run · affected · graph · lint · cache · doctor · ai    │
│  mobile · list · plugins (garmi-* binaries over versioned JSON/stdio)    │
├──────────────────────────────────────────────────────────────────────────┤
│  Workspace engine (internal/)                                            │
│  workspace (config, discovery, graph) → scheduler (DAG, cache)           │
│  → executors (go-build, go-test, wasm-build, ssr-build, graphql-gen,     │
│    typecheck, dev-serve) · generators (embedded templates) · ai (mcp)    │
├──────────────────────────────────────────────────────────────────────────┤
│  Application runtime (pkg/)                                              │
│  modkit (ModuleDef, Registry, lifecycle) · routing (router, tags)        │
│  gox (frontmatter, parser, engines) · mvc · uow · tsmap · mobile         │
│  observe (slog) · config (layered settings, redacted secrets)            │
├──────────────────────────────────────────────────────────────────────────┤
│  User application (composition root in cmd/<app>/main.go)                │
│  feature modules: domain types + ports │ adapters (sqlc/ent/gorm, http)  │
│  pages/*.gox · islands/*.go (TinyGo → WASM)                              │
├──────────────────────────────────────────────────────────────────────────┤
│  Go toolchain · TinyGo · gqlgen · goja · tsc                            │
└──────────────────────────────────────────────────────────────────────────┘
```

Dependencies point **downward only**. `pkg/` never imports `internal/`. Feature modules never
import each other's implementation files; they depend on exported ports.

**Dependencies: the standard library first**
([ADR 0009](docs/adr/0009-standard-library-first.md)). Garmi uses the Go standard library
wherever it has an equivalent, and a small Garmi package built on it where it does not. A
third-party module or tool stays only when neither would do.
[`docs/dependencies.md`](docs/dependencies.md) lists every remaining one, with the reason and
where it is used, and what ADR 0009 replaced. Adding one needs an issue, and an ADR if it
changes the architecture; it is added to that file in the same change. Garmi imports two
modules, goja and the MCP Go SDK. Tools (the TypeScript 7.1 compiler of ADR 0008, gqlgen and
goimports) are pinned in `internal/executors/tools.go`, installed on first use with
`go install`, and never imported; Garmi never runs a `tsc` from `PATH`. Tests use
`internal/testkit` (production code in `pkg/` never imports `internal/`; tests may import
`internal/testkit`).

---

## 3. The ModuleDef system

Every feature is a bounded context expressed as a `modkit.ModuleDef`:

```go
type ModuleDef struct {
    Name        string
    Imports     []Module // other modules whose Exports this module may use
    Providers   []any    // constructor functions (func(deps...) T or (T, error))
    Controllers []any    // constructor functions for controllers
    Exports     []any    // subset of Providers (or re-exported imports) visible to importers
}

type Module interface{ Def() ModuleDef }
```

Rules:

1. **Exports ⊆ Providers ∪ Exports(Imports).** `Registry.Validate` rejects anything else.
2. **Import graph is a DAG.** `Registry.Resolve` returns modules in dependency order and fails
   with an error naming the cycle (`a -> b -> a`).
3. **Provider identity is the constructor's first result type.** It is read once at boot to
   validate exports. It is never used to *build* anything.
4. **A module is the unit of encapsulation** that `garmi lint boundaries` enforces: another
   module may only use symbols that appear in this module's `Exports`.

**Inferred modules** ([ADR 0007](docs/adr/0007-convention-inferred-modules-and-page-defaults.md)).
A feature does not need a hand-written `module.go`. `garmi g wire` infers the `ModuleDef` from
the package (`internal/modinfer`) and writes it to `<feature>/module_gen.go`:

- A **feature** is a package directly under its project's root that declares an exported `New*`
  function or a type that gets a generated constructor. `cmd`, `pages`, `layouts`, `views`,
  `migrations`, `dist`, `internal`, `testdata`, `vendor`, `node_modules` and directories
  starting with `.` or `_` are never features.
- `Providers` are the exported `New*` functions (which must return a named type: a helper such
  as `NewID() string` is an error) plus the generated constructors. Those returning a type
  with `//go:route` methods are `Controllers`. `Name` is the package name.
- `Exports` are the constructors marked `//go:expose`, or every provider of a type marked
  `//go:expose`. Nothing else is exported; controllers never are.
- `Imports` are the other features the package imports in Go.
- A struct type gets a field-assigning `New<Type>` in `<feature>/new_gen.go` when the package
  declares none and the type is a controller, its name ends in `Service`, or it is marked
  `//go:provide`. Each field becomes a parameter, in declaration order. Writing `New<Type>` by
  hand takes over; a type with an embedded or function-typed field is skipped with a note.
- **A hand-written `ModuleDef` always wins**: the package is not inferred, and stale generated
  files are removed. `garmi g migrate` and `garmi g graphql` still write explicit modules.
- `garmi g wire --explain` prints why each entry was included.

---

## 4. Dependency injection strategy

**Constructor injection is the default and only DI mechanism for providers.**

- Providers are plain constructor functions: `func NewUserService(repo UserRepository, uow uow.UnitOfWork) *UserService`.
- The composition root (`cmd/<app>/main.go`) calls constructors explicitly, in order.
- `garmi g wire` *generates* that explicit call sequence from `ModuleDef`s so that a missing
  dependency is a **compile error**, not a runtime panic.
- **No reflection-based dependency resolution.** No container that inspects types at runtime
  to decide what to build.
- **Lifecycle uses the standard library** (ADR 0009). `pkg/modkit/lifecycle.go` runs
  `OnStart` hooks in order and rolls back the started ones if one fails, runs `OnStop` hooks in
  reverse and joins their errors, and `Run` waits for `SIGINT`/`SIGTERM` with
  `signal.NotifyContext`. It has no provider API, so it cannot grow into a resolver.

**What `garmi g wire --project <app>` generates** (all files start with `Code generated by garmi
g wire. DO NOT EDIT.` and are regenerated in place; hand-written files are never overwritten):

- `cmd/<app>/wire_gen.go`: a `Container` struct with one field per provider and controller,
  `Build(ext Externals) (*Container, error)` calling every constructor in module-import order,
  and `(*Container).RegisterRoutes(*routing.Router) error`. `Build` first checks that every
  external a constructor needs is non-nil (for example `Externals.Work` when no database is
  configured) and names the constructors that need it. In web apps it also emits
  `ViewSets() []mvc.ViewSet`, collected from every feature's exported `var Views` (§6.1).
- `<feature>/routes_gen.go`: `Register<Controller>Routes(r, c)` from the `//go:route` tags. A
  controller whose routes use middleware takes one more typed parameter per middleware, and
  each such route is registered on `r.Group("", m.Wrap, ...)` (see "Middleware" below).
- `<app>/api/openapi.json`: an OpenAPI 3.1 skeleton of the routes.
- `<feature>/module_gen.go` and `<feature>/new_gen.go` for inferred features (§3). Wire removes
  them when they are no longer needed, and refuses to remove a file without the generated
  header.
- `views/<dir>/props.gen.ts` and `pages/props.gen.ts`, the TypeScript types of the template
  variables, when the app has `.ts` templates there (ADR 0008, `internal/propsgen`). A view
  set's file holds `Props` (the ViewSet's `Vars` plus the app's `Globals`) and one
  `<View>Props` alias per `.ts` view; the pages file holds `PageProps` from `Globals`. Go types
  map the way `encoding/json` encodes them: `json` tags rename, `omitempty` makes a field
  optional, pointers, slices and maps may be `null`, `time.Time` and `[]byte` are strings,
  embedded structs are flattened. A `MarshalJSON` method, a channel, func, complex or generic
  type, or a type from outside the project is an error that names the variable and field:
  declare a view model type instead.

Values the app supplies itself (a `*sql.DB`, `uow.UnitOfWork`, a logger) are fields of a
hand-written `type Externals struct` in `cmd/<app>/main.go`. A constructor parameter resolves
against, in order: the module's own providers, the `Exports` of modules in its `Imports`, then
`Externals` fields, by exact type (`*T` and `T` are different). If a parameter cannot be
resolved, generation fails with the module, the constructor and the missing type.

**Middleware** ([ADR 0006](docs/adr/0006-middleware-config-and-adapter-generators.md)) is a
provider whose type has a `Wrap(http.Handler) http.Handler` method, so each middleware has its
own provider identity and `m.Wrap` is a `routing.Middleware`. It is attached in one of two
ways:

- App-wide: the composition root calls `router.Use(container.AuthGuard.Wrap)`.
- One controller or one route: a `//go:use Guard auth.RateLimit` comment on the controller type
  (every route) or on a `//go:route` method. Entries name a provider type, unqualified for the
  controller's own module or package-qualified for another module (the file need not import
  that package). `garmi g wire` resolves each entry like a constructor parameter: the module's
  own providers, the `Exports` of its `Imports`, then `Externals`. An entry it cannot resolve,
  or a project type without `Wrap`, is a generation error naming the file and line. When an
  entry resolves to an external, `Container` keeps `Externals` in an unexported `ext` field.
  The order is app-wide, then controller, then method, each as written.

`garmi g middleware <name> -p <app> -m <module> [--template basic|guard|recover]` writes the
type, its constructor (added to `Providers`) and a test, then runs `garmi g wire`. `basic`
(NestJS's interceptor) logs around the handler. `guard` (NestJS's guard) adds a
`<Name>Policy` port and a deny-all adapter; `ErrUnauthenticated` answers 401 and `ErrForbidden`
403 with a JSON body in api apps, and in web apps an unauthenticated browser is redirected to
`/login` with 303 while a forbidden one gets a 403 page. `recover` (NestJS's exception filter)
logs a panic with its stack and answers 500. Library modules get plain-text answers; mobile
apps are refused.

Rationale: reflection-based containers (Nest, Spring, `dig` used as a resolver) move wiring
errors to startup, hide the dependency graph from tooling, and cost latency on boot. Explicit
constructors keep the graph greppable, refactorable by `gopls`, and verifiable by the
compiler. Ordered start and stop hooks are a few dozen lines on the standard library, so no
lifecycle framework is needed either (ADR 0009 removed fx).

### 4.1 Configuration

[ADR 0006](docs/adr/0006-middleware-config-and-adapter-generators.md). `pkg/config` reads typed
settings with no struct tags and no reflection, using only the standard library.

- A `config.Source` looks up raw values by key. `config.OS()` reads the process environment,
  `config.Map` is an in-memory source for tests, `config.DotEnv(path)` reads a `.env` file (a
  missing file is empty), and `config.Layered(srcs...)` asks each source in order, so the first
  one that has a key wins.
- A `config.Reader` reads `String`, `Int`, `Bool`, `Duration`, `URL` and `Secret` values under a
  prefix, each with a default. `Require` marks keys that must be set. `Err` reports every
  missing (`ErrMissing`) or malformed (`ErrInvalid`) value at once.
- `config.Secret` prints `***` through `fmt`, `log/slog` and JSON. `Reveal` returns the value.
- A feature declares `type Config struct` and `func NewConfig(src config.Source) (Config, error)`
  in its package and lists `NewConfig` in `Providers`. Keys carry the module's name as a prefix
  (`PAYMENTS_BASE_URL`). `garmi g wire` builds it from the app's `Env config.Source` external, so
  bad settings stop `Build` at startup instead of failing at request time.

`garmi g config <module> -p <app> [--key NAME:type[=default]]...` writes `config.go`, its test
and the `NewConfig` provider, or adds keys to an existing `config.go`, and lists the keys in
`<app>/.env.example`. Types are `string`, `int`, `bool`, `duration`, `url` and `secret`; a key
with no default is required, and a secret never has one. It refuses mobile apps, and apps whose
`Externals` has no `Env config.Source` (it prints the edit). Library modules are allowed: the
apps that import them supply `Env`.

The api and web app templates read the composition root's own settings (`ADDR`,
`GARMI_LOG_LEVEL`, `GARMI_DB_DRIVER`, `DATABASE_URL`) through `loadAppConfig` in
`cmd/<app>/config.go`, from `config.Layered(config.OS(), dotenv)`, and pass the same source to
`Build` as `Env`. The workspace `.gitignore` ignores `.env` and `.env.*` except `.env.example`.

---

## 5. The `.gox` format

A `.gox` file is YAML frontmatter followed by an HTML body. In a `script: go` page (the
default) the body is a Go [`html/template`](https://pkg.go.dev/html/template) template
([ADR 0009](docs/adr/0009-standard-library-first.md)).

```gox
---
script: go          # go (default) | ts (opt-in, slower; implied by a <script lang="ts"> block)
ssr: true           # render on the server (default true)
wasm: counter       # optional island name (identifier)
layout: main        # layout name, or none (default: the folder's layout, then main)
platforms: [web]    # web (default) | ios | android  — mobile apps load only pages listing their platform
---
<h1>{{ .title }}</h1>
{{ range .users }}
  <li>{{ .Name }}{{ if .Admin }} (admin){{ end }}</li>
{{ else }}
  <p>No users.</p>
{{ end }}
```

- Variables are read with a dot (`{{ .title }}`); functions take their arguments without
  parentheses (`{{ upper .title }}`, `{{ if eq .form.ID 0 }}`,
  `{{ with index .form.Errors "name" }}{{ . }}{{ end }}`). Blocks are `if`/`else if`/`else`,
  `range`, `with` and `end`; comments are `{{/* … */}}`; `{{ define }}`, `{{ template }}` and
  `{{ block }}` make reusable pieces.
- Output is escaped by context: text, attributes, URLs (`javascript:` becomes `#ZgotmplZ`),
  JavaScript and CSS.
- Names come from the app's `Globals` (`site.go`), and for views from their `ViewSet` (§6.1). A
  nil pointer `(*T)(nil)` declares a variable of type T, a function value a function, any other
  value a constant, and a nil pointer to a function type a function supplied per render
  (`island`). `pkg/gox` type checks every page against these declarations when the app starts
  (`pkg/gox/check.go`): an unknown variable, field, method, map element type or template name
  stops startup with the `.gox` line and column. `garmi run ssr` and `garmi run typecheck` parse
  the templates, which needs no declarations.
- The scanner records the line and column of every segment, so diagnostics map back to the
  `.gox` source. Scriggo syntax from before ADR 0009 (`{% %}`, `{# #}`, `f(x)`, `m["k"]`) and
  the removed `engine` key are errors that name the replacement.

Missing frontmatter fields take their defaults; unknown keys are errors. Generators write only
keys that differ from the defaults, so most pages have no frontmatter at all (ADR 0007).

**Layouts** are `.gox` files too. A page with `layout: main` renders inside `layouts/main.gox`,
which places the page with `{{ Content }}`. The page and its layout are parsed into one template
set, so a page can override a `{{ block "title" . }}…{{ end }}` the layout declares. A page with
no `layout` key uses the layout that matches its folder, walking up
(`pages/admin/reports/q1.gox` tries `layouts/admin/reports.gox`, then `layouts/admin.gox`), then
`layouts/main.gox` if it exists; views under `views/` resolve the same way. `layout: none` opts
out, and layouts themselves get no default. A `<script lang="ts">` block implies `script: ts`;
it conflicts with an explicit `script: go`.

**TypeScript mode** (`script: ts`) is opt-in only. Server-side TS runs on goja, is type-checked
by the native TypeScript 7.1 compiler (§7), is documented as **slower**, and is **excluded from
performance-sensitive pages**. TS lives in `<script lang="ts">` blocks.

**`.ts` templates** ([ADR 0008](docs/adr/0008-typescript-templates-on-the-native-compiler.md))
are the other TypeScript option: a page, view or layout written as a plain TypeScript module
next to the `.gox` files (`pages/users/[id].ts` → `GET /users/:id`).

```ts
import { html, type SafeHTML, type PageOptions } from "garmi";
export const page = { layout: "admin" } satisfies PageOptions; // optional; the frontmatter keys
export default function render(p: Props): SafeHTML {           // a layout: (p, content) => SafeHTML
  return html`<h1>${p.title}</h1>`;
}
```

- `html` is a tagged template that HTML-escapes every value, quotes included, so values are safe
  in text and quoted attributes. Nested `html` results and arrays of them are inserted as is;
  only `html` and `raw()` create such values, so data cannot impersonate them. `url()` passes
  `http`, `https`, `mailto` and relative URLs and turns anything else into `#`. Escaping is not
  contextual like `html/template`'s: never interpolate into unquoted attributes, `<script>` or `<style>`.
- Imports: `"garmi"` and relative paths only (no npm packages, no `node_modules`).
- Template variables reach the module as JSON (`encoding/json`), so `json` tags apply; function
  values such as `island` are left out, and declared variables that are missing get their zero
  value. `garmi g wire` writes their types to `props.gen.ts` (§4).
- `.ts` and `.gox` mix freely: a `.ts` page may use a `.gox` layout and the reverse. A layout
  name, view name or route defined in both languages is an error.
- `garmi run ssr` compiles them (§7) into `dist/ssr/ts/<path>.js` with
  `dist/ssr/ts/manifest.json`, which holds the SHA-256 of each source. `mvc.Load` refuses a
  missing or stale entry (`ErrTSNotCompiled`, listed in `Views.Warnings`), and `garmi run
  serve` recompiles on change. Like `script: ts`, they render on goja and are slower than
  `script: go` pages.

---

## 6. SSR, islands and WASM pipeline

```
request → router → controller → view model ─┐
                                            ▼
            .gox (html/template, checked at startup) → HTML stream (Transfer-Encoding: chunked)
                                            │
                         <garmi-island name="counter" data-state="…">
                                            ▼
     browser loads /_garmi/islands/counter.wasm + wasm_exec glue (per route)
                                            ▼
            island reads window.__INITIAL_STATE__[id] and hydrates selectively
```

- **SSR** with `html/template`; templates are compiled and type checked once at startup;
  responses stream in chunks.
- **Islands** are Go packages compiled with **TinyGo** (smaller and faster to load than
  standard Go+WASI; see the risk register for benchmark provenance).
- **Per-route code splitting**: a page ships only the islands its frontmatter names.
- **Selective hydration**: static HTML stays static; only island roots hydrate.
- **State contract**: the server serializes each island's props into
  `__INITIAL_STATE__` keyed by island instance ID; the island must accept exactly that JSON.
- The `wasm-build` executor (`garmi run wasm`) compiles each `islands/<name>` main package with
  `tinygo build -target wasm` into `dist/wasm/<name>.wasm` and copies TinyGo's `wasm_exec.js`
  next to it. Without TinyGo it fails with `ErrTinyGoNotAvailable`; nothing falls back to
  standard Go WASM.
- `pkg/mvc` serves `mvc.Options.Islands` (the web template passes `dist/wasm`) at
  `/_garmi/islands/` and gives every `.gox` page the template function
  `{{ island "counter" .state }}`. It writes `<garmi-island name="counter" id="counter-1">`,
  stores `state` as JSON in `window.__INITIAL_STATE__["counter-1"]`, and loads the glue and
  `counter.wasm` once per response. Using an island other than the one named by the page's
  `wasm` frontmatter, or a state that is not JSON, is a render error, which enforces per-route splitting.
- `garmi g wasm-component <name> -p <app>` scaffolds `islands/<name>/main.go` (`js && wasm`
  build tag, `syscall/js`, a `State` struct that must match the server's value) and adds the
  `wasm` task to `project.yaml`.

### 6.1 Controller-rendered views (MVC)

[ADR 0005](docs/adr/0005-controller-rendered-views-and-resource-generator.md). A web app has two
kinds of templates:

- **Pages** (`pages/`) are file-routed (`pages/users/[id].gox` → `GET /users/:id`) and get their
  variables from the app's `site.Data`.
- **Views** (`views/`) are never routed. A controller renders one with
  `views.Render(w, r, "products/show", status, vars)`; `mvc.Redirect` answers 303 after a
  successful POST. Views use the same layouts; `Options.ViewData` (the app's `site.Data`)
  supplies base variables such as `title`, which the controller's `vars` override.

Templates are type checked when they are compiled (§5), so each feature declares its views'
variables and their Go types in a `var Views = mvc.ViewSet{Dir: "products", Vars:
{"product": (*Product)(nil), ...}}`. A view compiles with the app's `Globals` plus its set's
`Vars`; using an undeclared variable fails at startup, not at request time. `garmi g wire`
collects the sets into `ViewSets()`, and the web composition root loads views before `Build`
and injects `*mvc.Views` (an external) into controllers. Views are web-only: mobile builds skip
`views/`. Tests pass `OnlyViewSets: true` to compile just the views they declare.

A view may also be a `.ts` template (§5), `views/products/show.ts`, rendered by the same
`views.Render(…, "products/show", …)`. Its data still comes from the ViewSet's Go types, as
JSON, and `garmi g wire` turns those types into `views/products/props.gen.ts` (§4), so
`import type { ShowProps } from "./props.gen"` makes the compiler check the view against Go.
Variables a controller does not pass get their zero value, as in `.gox` views.

Web apps wrap their router in Go's `http.CrossOriginProtection`, which rejects cross-origin
POST, PUT and DELETE requests (CSRF) using `Sec-Fetch-Site` and `Origin`. Forms use GET and
POST only. Web apps get optional `DB` and `Work` externals, opened only when `GARMI_DB_DRIVER`
and `DATABASE_URL` are set.

`garmi g resource <name> -p <app> [--web <web-app>]` generates a wired CRUD feature:

| Target | Generates |
|---|---|
| web app | module, sqlc repository (list/get/create/update/delete), UoW service, HTML controller, `views/<name>/{index,show,form}.gox` and their `ViewSet`, migration, tests |
| api app | the same model with a JSON controller (201/204/400/404/422), migration, tests |
| api app with `--web <web>` | additionally, in the web app: a `Store` port with an HTTP client adapter for the api (base URL from `<API>_URL`, read through the `Env` external), an HTML controller and views; the web app holds no database code |

It refuses libraries, apps that are neither api nor web, and web apps from before ADR 0005
(naming the edits they need), then runs `garmi g wire` on every app it touched.

---

## 7. TypeScript 7.1 on the native compiler

Used **only** when a page declares `script: ts`. In such a page, `{{ }}` and `{% %}` contain
TypeScript; `<script lang="ts">` blocks hold module-level declarations, including an optional
`interface Props` (default `Record<string, any>`); `raw(v)` marks trusted HTML. Everything runs
on Go: the compiler is the Go port of TypeScript (ADR 0008), and Node.js is not used.

1. **Generate** (`pkg/gox`, `GenerateTS`): the page becomes one TypeScript module. Script
   blocks are copied verbatim, then comes `export function render(props: Props, __out: GoxOut)`
   with text as `__out.text("…")`, expressions as `__out.expr((…))` and statements verbatim,
   then a prelude declaring `GoxOut` and `raw`. Every copied range is recorded as a mapping, so
   positions map both ways (`ToSource`, `ToGenerated`).
2. **Compile** (`pkg/tsmap`): the modules are written to `dist/ts/gox/<page>.gox.ts`, next to
   `dist/ts/tsconfig.json` (strict, `target: es2017`, `module: commonjs`, `lib: ["es2017"]`,
   `types: []`, `noEmitOnError`) and `dist/ts/garmi.d.ts`. One `tsc -p dist/ts/tsconfig.json
   --pretty false` run checks them together with the project's `.ts` files.
3. **Map back**: `tsc` reports `file(line,col): error TSnnnn: message` (UTF-16 columns). Lines
   in a generated module are converted to `.gox` line and byte column; errors inside generated
   scaffolding point at the nearest mapped range. Other files keep their own positions.
4. **Run**: `garmi run ssr` compiles the pages with emit and writes `dist/ssr/ts/<page>.js`,
   whose first line is `// garmi:gox-sha256=<source hash>`. At request time `pkg/gox`'s goja
   engine runs it from a pool of VMs; output is HTML-escaped unless wrapped in `raw()`, and a
   `.gox` layout (`HTML.CompileLayout`) can wrap the result. A missing or stale file yields
   `ErrTSNotCompiled`: `mvc.Load` lists the page in `Views.Warnings` and the page returns 500,
   so nothing silently serves outdated code.
5. **Expose**: `garmi run typecheck` and the MCP tool `typecheck_gox`. The MCP tool
   `resolve_types` asks the compiler's language server (`tsc --lsp --stdio`, `tsmap.LSP`) for
   the hover type at a position in a `script: ts` page (mapped with `ToGenerated`) or a `.ts`
   file. The MCP server keeps one language server per project and restarts it when the
   project's tsconfig changes.
6. **The compiler** is `executors.ToolTsc` (TypeScript `7.1.0-beta`, pinned by commit). The
   first `ssr` or `typecheck` run builds it with `go install` into the user tool cache (about a
   minute). The build needs Go 1.27, which the go command downloads when `GOTOOLCHAIN=auto`, the
   default. `GARMI_TSC` may name another native build reporting 7.1 or later. When none can be
   found or built, the error is `ErrTscNotAvailable`: `typecheck` skips TypeScript with that
   message (option `requireTS: true` makes it fail), `--no-typecheck` skips TypeScript
   explicitly, and `ssr` keeps previously compiled JavaScript.

`garmi run typecheck` covers Go (`go vet`), `.gox` parsing as `html/template`, `.gox` TS pages
and standalone `.ts` files as one cacheable task. The compiler version is part of the cache keys
of `typecheck` and `ssr`. `garmi doctor` reports the cached compiler and its version.

---

## 8. Persistence architecture

### 8.1 Repository-first

The **repository interface is the architectural seam**. The domain declares the interface it
needs; an adapter implements it.

```go
// users/domain.go  (port)
type UserRepository interface {
    ByID(ctx context.Context, s uow.Session, id UserID) (User, error)
    Save(ctx context.Context, s uow.Session, u User) error
}
// users/repo_sqlc.go  (adapter)
```

| Engine | Status | Use for |
|---|---|---|
| **sqlc** | **Default** | Compile-time-checked SQL, no reflection (≈31.7M ns/op at 15k rows vs GORM ≈59.3M in the cited benchmark) |
| **Ent** | Opt-in | Relationship-heavy domains, graph traversal |
| **GORM** | Opt-in | Rapid prototyping only — carries a documented performance tax |

`garmi g repository --engine=sqlc|ent|gorm` scaffolds the interface, the implementation and the
provider registration in the module's `ModuleDef`.

### 8.2 Unit of Work

`pkg/uow` provides an **explicit, session-scoped transaction object**:

```go
err := work.Do(ctx, func(ctx context.Context, s uow.Session) error {
    u, err := users.ByID(ctx, s, id)
    if err != nil { return err }
    return audit.Record(ctx, s, "viewed", u.ID)
})
```

- Commit on `nil`, rollback on error, rollback-and-re-panic on panic.
- The `Session` is **passed as an argument** to every repository call. It is **never stored in
  `context.Context`**. There are **no ambient or proxy transactions** — this avoids Spring's
  `@Transactional` self-invocation and proxy-boundary pitfalls.
- Nested `Do` on the same `UnitOfWork` is rejected (`ErrNestedUnitOfWork`): pass the existing
  `Session` down instead, so transaction scope is always visible at the call site. (Detection
  uses a private in-flight marker in the context. The marker carries no transaction and cannot
  be used to reach one.)
- `uow.Direct(db)` gives a non-transactional `Session` for single-statement work, so
  repositories always take a `Session` either way.
- `Session.DB()` returns a `DBTX` with sqlc's method set, so sqlc-generated `Queries` accept it.
- `garmi g module --with-repository` scaffolds a UnitOfWork-aware service constructor.

### 8.3 Hexagonal Lite

- **Ports** (interfaces) live with domain types in the feature package.
- **Adapters** (sqlc/ent/gorm repos, HTTP controllers) live in the *same* feature package, in
  separate files.
- **Composition root** is `cmd/<app>/main.go` (or generated wiring).
- **No** three-layer `domain/application/infrastructure` directory tree.

`garmi g adapter <name> -p <app> -m <module> --port <Port> [--http] [--replace]`
([ADR 0006](docs/adr/0006-middleware-config-and-adapter-generators.md)) scaffolds the adapter
half for anything that is not persistence (`garmi g repository` covers that). It reads the
port's method set and writes one stub per method; each stub returns
`fmt.Errorf("smtp.Send: %w", errors.ErrUnsupported)`, or panics with it when the method has no
error result, so nothing fakes a result. The constructor returns the port type, so
`garmi g wire` binds the port to this adapter, and a generated test calls every method. If
the module has no such interface, the port is created in `domain.go` with one example method.
`--http` adds a JSON `do` helper whose base URL and timeout come from the module's `Config`
(`<NAME>_BASE_URL`, required, and `<NAME>_TIMEOUT`, default 10s, added through
`garmi g config`). A module has one provider per port: a second adapter is refused unless
`--replace` swaps the entry in `Providers` (the old file stays). In an inferred module (§3),
`--replace` instead renames the old constructor to its unexported form in every file of the
package, tests included, and moves its `//go:expose` to the new one. Mobile apps are refused.

### 8.4 DDD-lite

- **Bounded contexts** = modules. **Ubiquitous language** = domain types named in the
  business's words. **Repositories** = one per aggregate.
- **No** formal aggregate-root base types, **no** value-object ceremony.

### 8.5 DRY, the Go way

"A little copying is better than a little dependency." There is **no generic `BaseRepository[T]`**.
Each feature declares the interface it actually needs. Duplicating a small query across two
bounded contexts is acceptable and preferable to coupling them.

### 8.6 Boundary rules (enforced by `garmi lint boundaries`)

1. A module may only use symbols listed in another module's `Exports`.
2. A feature package may not import another feature's implementation files.
3. `pkg/platform` may not import any feature.
4. A feature that uses another module must list it in `ModuleDef.Imports` (inferred modules
   import every feature they use).
5. An inferred feature's `module_gen.go` and `new_gen.go`, and the `props.gen.ts` files of
   `.ts` templates, must match what `garmi g wire` would write now; a missing, stale or
   unneeded generated file is a `generated` violation.

`//go:use` entries are checked by `garmi g wire`, not by the linter: an entry that names another
module's middleware resolves only if that module is in `Imports` and the middleware is in its
`Exports`.

The linter is a real analyzer (`internal/lint`). It parses every package with `go/parser`
and treats any package with a package-level `modkit.ModuleDef` literal as a feature, as well as
every package whose module `internal/modinfer` infers (§3); it infers from the source, so a new
feature is checked before wire has run. A
feature's public surface is computed from the literal: the module symbol, the `Exports`
identifiers, local types in the signatures of exported constructors, and the method
signatures of those types. Violations print `file:line:col: [rule] message` and a `hint:` with
the fix. `package main` (the composition root) is exempt from the exports rule. Test files
are skipped.

---

## 9. CLI reference

| Command | Purpose | Phase |
|---|---|---|
| `garmi --help`, `garmi version` | Help and version | 1 |
| `garmi new <ws> [--ai=claude,cursor,copilot,codex] [--garmi-path]` | Scaffold workspace; `--ai` also writes every target's AI files | 2 (AI: 3) |
| `garmi g app <n> [--kind api\|web\|lib] [--ts]` | App under `apps/` or library under `libs/`; adds to `go.work`. `--ts`: web app with `.ts` layout and index page | 2, ADR 0008 |
| `garmi g module\|controller\|service\|page\|repository\|migration\|wire` | Generators (`--dry-run`, `--force`, conflict detection); `page --ts` writes a `.ts` page | 2 |
| `garmi g module <n> [--with-repository] [--explicit]` | Feature package whose module `garmi g wire` infers into `module_gen.go`; `--explicit` writes a `module.go` (§3) | ADR 0007 |
| `garmi fmt [-p <project>] [--check]` | Run the pinned `goimports` on hand-written Go files (generated files are skipped); generators also run it on what they write when it is already installed | ADR 0007 |
| `garmi g wire -p <app> [--explain]` | `wire_gen.go`, routes, OpenAPI, inferred `module_gen.go`/`new_gen.go`, and `props.gen.ts` for `.ts` templates; `--explain` says why each entry was inferred (§3, §4) | ADR 0007, 0008 |
| `garmi g graphql\|wasm-component` | GraphQL schema + resolvers + TS types; WASM island | 3 |
| `garmi g middleware <n> -p <app> -m <module> [--template basic\|guard\|recover]` | Middleware provider with a `Wrap` method, attached app-wide or with `//go:use` (§4) | ADR 0006 |
| `garmi g adapter <n> -p <app> -m <module> --port <Port> [--http] [--replace]` | Adapter stubs for a port, optionally over HTTP (§8.3) | ADR 0006 |
| `garmi g config <module> -p <app> [--key NAME:type[=default]]...` | Module settings read from the app's `Env` (§4.1) | ADR 0006 |
| `garmi g resource <n> -p <app> [--web <web-app>] [--explicit] [--ts]` | Wired CRUD feature: MVC pages (web), JSON API (api), or both (§6.1); `--ts` writes `.ts` views | ADR 0005, 0008 |
| `garmi g mobile-app <n> [--web <app>] [--app-id id]` | WebView app (Go + iOS/Android shells) sharing a web app's pages | 4 |
| `garmi g mobile-lib\|mobile-native\|interop-flutter <n>` | gomobile-bind library; experimental GOX `.goxui` app; Flutter dart:ffi bridge | 4 |
| `garmi g migrate <src> --from=nestjs\|express\|nextjs -p <app> [--module m]` | NestJS modules → `ModuleDef` packages; Express routes → controllers; Next.js pages → `.gox` | 4 |
| `garmi run <task> [project...] [--skip-cache] [--parallel N] [--watch] [--affected --base ref] [--no-typecheck]` | build, test, ssr, graphql, typecheck (Go, `.gox`, TS), wasm, serve | 2 (serve, wasm, TS: 3) |
| `garmi affected [--base=ref] [--explain]` | Projects affected by a change | 2 |
| `garmi graph [--dot\|--json] [--validate]`, `graph deps`, `graph rdeps` | Project graph | 2 |
| `garmi lint boundaries` | Module boundary analyzer | 2 |
| `garmi cache stats\|clean\|verify` | Cache observability and defect detection | 2 |
| `garmi list` | List projects and tasks | 2 |
| `-C, --cwd <dir>` | Global: run as if started in `<dir>` | 2 |
| `garmi doctor` | Toolchain validation (Go, TinyGo, gqlgen, TypeScript 7.1, AI tools, mobile) | 2 (mobile: 4) |
| `garmi ai init [--targets] [--packs]\|sync [--check] [--force]\|add\|remove\|status\|doctor\|mcp [--http addr]` | AI integration lifecycle | 3 |
| `garmi mobile init <n>\|build --platform p [proj]\|dev [proj]\|run --platform p [proj]\|doctor [--platform p]` | Mobile workflow (build = `ios`/`android` task; run = build + adb / simctl install and launch) | 4 |

**Plugins** are external binaries named `garmi-*` on `PATH` that speak a versioned JSON protocol
over stdio. Go's `plugin` package is not used (it is platform-limited and needs exact toolchain
matching).

---

## 10. Workspace model schemas

`go.work` is the **source of truth for Go module membership**. Garmi never duplicates it.

### 10.1 `garmi.yaml`

```yaml
version: 1
discovery:            # globs that locate project.yaml files
  - apps/*
  - libs/*
cache:
  dir: .garmi/cache
  remote: {}          # optional: { kind: s3|gcs, url: … }
parallel: auto        # auto = runtime.NumCPU()
globalInputs:         # hashed into every task key
  - go.work
  - garmi.yaml
targetDefaults:
  build: { executor: go-build, inputs: ["**/*.go", "go.mod", "go.sum"], outputs: ["dist/"] }
  test:  { executor: go-test,  inputs: ["**/*.go", "go.mod", "go.sum"] }
```

### 10.2 `project.yaml` (one per project)

```yaml
name: api
kind: app                 # app | lib  (lib build: { main: ./..., output: "" } compiles without a binary)
dependencies: [shared]    # must match import analysis (garmi graph --validate)
tasks:
  build: { executor: go-build, options: { main: ./cmd/api } }
  test:  { executor: go-test }
  serve: { executor: dev-serve }
env: [DATABASE_URL]       # env vars hashed into cache keys
```

### 10.3 `garmi-ai.yaml`

```yaml
version: 1
targets: [claude, cursor, copilot, codex]
packs: [garmi-core, garmi-backend, garmi-frontend, garmi-devops]
mcp: { transport: stdio }
rules: { agentsMd: managed-block }
```

---

## 11. Dependency graph and cache design

**Graph sources**: `go list -m -json all`, `go mod graph`, `go list -deps -json ./...`, and
`package.json` workspace dependencies. Nodes are projects; edges are dependencies.

- **Cycles are rejected at construction time** with an error naming the cycle.
- `garmi graph --validate` fails on cycles **and** on edges present in import analysis but
  absent from `project.yaml` (undeclared dependencies).
- Output formats: DOT, JSON, ASCII. `deps` / `rdeps` show forward/reverse closure.

**Scheduler**: DAG of `(project, task)` nodes, topological execution, parallelism
`runtime.NumCPU()`. The clock and cache are injected so the scheduler is deterministic in tests.

**Cache key** = SHA-256 over: sorted input file paths and contents (outputs excluded), declared
env var names and values (unset is distinct from empty), the executor command, args and toolchain
identity, `globalInputs`, the keys of upstream tasks, and the sources of transitive dependency
projects. Local backend: `.garmi/cache/entries/<key>/` (`meta.json`, logs, output files), written
atomically and hash-checked on read; cumulative hit/miss counts in `.garmi/cache/stats.json`.
The remote backend is a `Cache` interface with S3/GCS stubs that return
`ErrRemoteCacheNotConfigured`, and `garmi run` warns when `cache.remote` is set. `garmi cache
verify` fills the cache, re-executes a seeded sample of cached tasks with the cache bypassed,
and compares outputs byte-for-byte to detect non-hermetic tasks.

**Executors** (`internal/executors`):

| Executor | Does | External tool |
|---|---|---|
| `go-build` | `go build -trimpath -buildvcs=false [-tags] [-ldflags] [-buildmode] -o dist/<p>` (no VCS stamp: the git revision is not a cache input; stamp versions with `-ldflags -X`) | go |
| `go-test` | `go test -json`, per-package summary, failing output; `--watch` | go |
| `ssr-build` | Parses every `.gox` page with its layout as `html/template`, writes `dist/ssr/manifest.json` | none |
| `ssr-build` (TS) | Also compiles `script: ts` pages into `dist/ssr/ts` with the native TypeScript 7.1 compiler | go (builds the pinned `tsc`) |
| `graphql-gen` | `gqlgen generate` (requires `gqlgen.yml`), then `graph/client/types.ts` from the schema | gqlgen |
| `typecheck` | `go vet`, `.gox` parse as `html/template`, TS pages and `.ts` files via `pkg/tsmap` | go (pinned `tsc`, optional) |
| `wasm-build` | `tinygo build -target wasm` per island → `dist/wasm`, plus `wasm_exec.js` | TinyGo |
| `dev-serve` | `go build` + restart on `.go`/`.sql` changes, reverse proxy with SSE HMR, `.gox`/CSS/island watchers (long-running, never cached) | go, TinyGo (optional) |
| `mobile-build` | Checks every prerequisite first, then `gomobile bind` → `dist/mobile/{android/garmi.aar,ios/Garmi.xcframework}` and Gradle `assembleDebug` / XcodeGen + `xcodebuild` (simulator); `mode: bind` stops after bind, `mode: native` needs `goxui` (never cached) | gomobile, Android SDK + NDK r26+, JDK 11+, Gradle, Xcode 15+, XcodeGen |

**Dev serve** (`garmi run serve`): the `dev-serve` executor builds the app with
`go build -o dist/dev/app <main>` and runs it in its own process group with `GARMI_DEV=1` and
`ADDR` set to an internal port. A change to a `.go` or `.sql` file (not tests, `testdata`,
`dist`, `pages`, `layouts` or `islands`) rebuilds it; on success the old process gets an
interrupt, then a kill after 2 seconds, and the new one starts. A failed build prints the
compiler errors and keeps the running app (ADR 0009). The
web template's `site.FS()` then reads pages from disk, and `mvc.Options.Reload` reloads changed
pages without restarting. A reverse proxy on `port` (default 8080) appends an HMR client to
HTML responses (streaming is preserved) and serves Server-Sent Events at `/__garmi/hmr`.
`reload` is sent after `.gox` changes (which also re-run `ssr-build`), island rebuilds and app
restarts; `css` is sent after stylesheet changes. When the app is down the proxy serves a
"restarting" page that reloads itself. Long-running executors implement
`scheduler.LongRunning`: their output is streamed line by line with a project-coloured
`project:task │` prefix (sub-processes `:app`, `:watch`, `:ssr`, `:wasm`). Ctrl-C/SIGTERM
interrupts the whole process group.

For tools that can be pinned (gqlgen, goimports), Garmi uses the binary on `PATH` if there is
one, and otherwise runs `go run <pkg>@<pinned version>`. If neither works, the error names the
tool and the fix.

**Affected**: `git diff <base>` → changed files → owning projects → walk reverse edges →
transitive dependents. `--explain` prints the reason chain for every selected project.

---

## 12. AI integration

`garmi-ai.yaml` is the canonical manifest. Adapters render it into each tool's native layout:

| Target | Paths written |
|---|---|
| Claude Code | `.claude/skills/<name>/SKILL.md`, `.claude/agents/<name>.md`, `.claude/rules/`, `CLAUDE.md` (imports `@AGENTS.md`) |
| Cursor | `.cursor/skills/<name>/SKILL.md`, `.agents/skills/`, `.cursor/agents/<name>.md`, `.cursor/rules/*.mdc`, `AGENTS.md` |
| Copilot | `.github/agents/*.agent.md`, `.github/skills/`, `.github/copilot-instructions.md` (also discovers `.claude/skills/`, `.agents/skills/`) |
| Codex | `.agents/skills/<name>/SKILL.md`, `.codex/agents/<name>.toml`, `AGENTS.md` |

**Skill packs**: `garmi-core` (module, controller, page, wasm, generator), `garmi-backend`
(graphql, mvc, testing, persistence), `garmi-frontend` (ssr, islands, routing), `garmi-devops`
(affected, cache, deploy), `garmi-mobile` (shared, capabilities, build, native);
`garmi-ts-templates` is a separate opt-in pack.

**Agents**: `garmi-backend-architect`, `garmi-frontend-builder`, `garmi-fullstack-feature`,
`garmi-release-engineer`.

**MCP server** (`garmi ai mcp`, `github.com/modelcontextprotocol/go-sdk`, stdio default, HTTP
optional): `workspace_graph`, `affected_projects`, `task_runner` (only tasks declared in the
project's `project.yaml`), `cache_status`, `generator_invoke`, `typecheck_gox`, `resolve_types`.

**Skill placement** avoids duplicates when tools read each other's directories. Claude Code
uses `.claude/skills` and Codex uses `.agents/skills`. Cursor uses `.agents/skills` when Codex is
also a target, and `.cursor/skills` otherwise. Copilot gets `.github/skills` only when neither
Claude Code nor Codex is a target, because it discovers both directories. Rules: `.claude/rules/gox.md` (`paths:
**/*.gox`), `.cursor/rules/gox.mdc` (`globs`), and the general rules in a managed block of
`AGENTS.md`, which `.github/copilot-instructions.md` repeats. `CLAUDE.md` must import
`@AGENTS.md`. MCP configuration goes to `.mcp.json` (Claude Code), `.cursor/mcp.json`,
`.vscode/mcp.json` (Copilot, `servers`) and a `[mcp_servers.garmi]` block in
`.codex/config.toml`.

**Ownership**: every generated unit is a *fragment*: a whole file, a Markdown or TOML block
between `garmi:ai:begin`/`garmi:ai:end` markers, one JSON key, or a required line. Content
outside fragments belongs to the user and is preserved. `garmi-ai.lock` records each
fragment's path, kind, target and SHA-256. A sync compares disk, lock and the rendered
manifest. The states are `ok`, `missing`, `outdated` (Garmi or the manifest changed),
`modified` (hand-edited; overwritten by sync), `conflict` (an existing file Garmi did not write;
refused unless `--force`) and `stale` (no longer generated). Stale files are removed, except
hand-edited ones, which are kept and reported.

**Lifecycle**: `garmi ai init` (creates or updates the manifest, then syncs; `garmi new --ai`
runs it too), `sync` (`--check` exits non-zero on drift for CI), `add <pack>`, `remove <pack>`,
`status`, `doctor` (manifest, skill frontmatter: name = directory, lower-case, ≤64 chars,
description ≤1024 chars; agent files; MCP config, where a missing config is a warning; the
`@AGENTS.md` import; `garmi` on `PATH`; drift), and `mcp` (`--http addr` serves
`http://addr/mcp`).

---

## 13. Mobile strategy

**Default: Wails-style WebView.** A mobile app (`garmi g mobile-app`, `apps/<n>`) is Go: the
same `.gox` pages and `modkit` modules as the web app, compiled for `GOOS=ios`/`android` with
`gomobile bind`, and served in-process to a native WebView:

```
 native shell (Swift / Kotlin)            Go (gomobile-bound package apps/<n>/mobile)
 ┌──────────────────────────┐  Start(host) ┌────────────────────────────────────────────┐
 │ WKWebView / WebView      │─────────────▶│ app.New(gmobile.NewBridge(host), false)     │
 │  loads http://127.0.0.1: │◀── URL ──────│ gmobile.Serve: 127.0.0.1:0, token → cookie  │
 │ GarmiHost.call(cap, m, p)│◀── JSON ─────│ pkg/mobile.Capabilities (Share, Haptic, …)  │
 └──────────────────────────┘              └────────────────────────────────────────────┘
```

- **Pages**: `mvc.Options{Platform, Layout: "mobile"}` loads only pages whose frontmatter lists
  the platform (`platforms: [web, ios, android]`) and renders them in `layouts/mobile.gox`.
  `--web <app>` reuses that web app's `site.Files`, `site.Globals` and `site.Data`, so pages
  and page data are written once; shared logic lives in `libs/*` modules.
- **Server**: `gmobile.Serve` listens on loopback only and requires a per-launch random token
  (query once, then an HttpOnly SameSite=Strict cookie); other local apps get 403.
- **Capabilities**: `pkg/mobile.Capabilities` (share, secure storage, biometrics, geolocation,
  haptics, camera, notifications, battery, network, safe-area insets) is an interface
  injected by constructor. On devices it is a JSON bridge to the shell's `Host`; elsewhere
  `Unavailable`. Unsupported calls return `*CapabilityError` (`errors.Is` →
  `ErrCapabilityNotAvailable`) naming capability and platform. Build-tagged `ios.go`,
  `android.go` and `desktop.go` set `mobile.Current()`.
- **Build**: the `mobile-build` executor (tasks `ios`, `android`) validates gomobile, Xcode /
  XcodeGen or Android SDK / NDK r26+ / JDK 11+ / Gradle *before* invoking anything and reports
  every missing prerequisite with its fix. `garmi mobile dev` previews in a desktop browser
  (`GARMI_MOBILE_PLATFORM=android` for the Android page set).
- **Opt-in alternatives**: `g mobile-lib` (gomobile-bind library for SwiftUI/Compose apps),
  `g mobile-native` (GOX native UI, `.goxui`, experimental: needs an external `goxui`
  compiler, otherwise `ErrGOXNotAvailable`), `g interop-flutter` (Go `Call(method, json)`
  exported from a cgo C shared library + a `dart:ffi` binding; Bridra/Synurang bridges can wrap
  the same message shape but are not scaffolded).
- `garmi doctor` / `garmi mobile doctor` report gomobile, Xcode version, XcodeGen, signing
  identities (advisory), ANDROID_HOME, ANDROID_NDK_HOME (r26+), JDK 11+.

**Migrations** (`garmi g migrate`) are scaffolds, not translators. NestJS: every `@Module`
becomes a package with `ModuleDef`, DTO/entity structs, services (constructor injection of
module-local services) and controllers with `//go:route` handlers that decode params, query and
body and call the service; ported method bodies are left as `TODO(migrate)` comments returning
`ErrNotImplemented` (HTTP 501). Express: `router.get(...)`/`app.post(...)` (with `app.use`
mount prefixes) become controller methods answering 501. Next.js: `pages/**` and
`app/**/page.tsx` become `.gox` stubs; API routes, layouts and catch-all routes are reported,
not converted. The output always compiles and wires (`garmi g wire`).

---

## 14. Risk register

| # | Risk | Likelihood | Impact | Mitigation |
|---|---|---|---|---|
| R1 | TypeScript 7.1 is pinned to a beta commit (`7.1.0-beta`, a pseudo-version: the tag is not a Go module version), and building it needs Go 1.27 while Garmi's floor is 1.26 | Med | Med | One line (`ToolTsc.Version`) moves the pin, reviewed like a dependency upgrade; `GOTOOLCHAIN=auto` fetches Go 1.27; `ErrTscNotAvailable` and `--no-typecheck` when it cannot; TS mode opt-in (ADR 0008) |
| R2 | Cited benchmarks (sqlc vs GORM ns/op, TinyGo 1.9×/5×) don't reproduce on our workloads | Med | Low | Treat as guidance; add `tests/bench` before making performance claims in user docs |
| R3 | gqlgen versioning: the importable module is `github.com/99designs/gqlgen` (v0.17.x line, no `/v2` path) | High | Low | Pin the latest tagged release in Phase 2 |
| R4 | The `.gox` type checker (`pkg/gox/check.go`) re-implements part of `text/template`'s semantics and can drift from it; `html/template` renders more slowly than code-generated templates | Low | Med | Table tests for every construct; an execution error still names the template position; golden tests pin output; a hot page can render from a Go handler |
| R5 | TinyGo lags Go releases and lacks parts of the stdlib | Med | Med | Islands restricted to a documented subset; `garmi doctor` checks the version pairing |
| R6 | Garmi-owned replacements for removed dependencies (`internal/testkit`, the command layer, `pkg/yaml`, the restart loop and the template checker) are code to maintain | Med | Low | Each covers only what Garmi uses, with table tests; `docs/dependencies.md` tracks what remains third-party |
| R7 | AI tool paths change upstream | Med | Med | Adapters isolated per target; `garmi ai doctor` validates layout |
| R8 | Mobile WebView toolchains are heavy and platform-specific; the Swift/Kotlin shells and Gradle/XcodeGen builds were not run in CI (developed on Linux without Xcode or an Android SDK) | High | Med | Go side verified (`GOOS=android go vet`, unit tests, desktop preview); `mobile-build` fails fast with actionable errors; validate shells on macOS + Android SDK before release |
| R10 | gomobile's generated Swift/ObjC names (`MobileStart`, `MobileHostProtocol`) and Java names (`mobile.Mobile`, `mobile.Host`) follow gomobile's documented prefixing but were not compiled here | Med | Med | Names live only in the two shell templates; fix there once verified |
| R11 | GOX native UI (`.goxui`) has no shipped compiler | High | Low | Marked experimental; builds return `ErrGOXNotAvailable`; WebView is the default |
| R12 | Bridra/Synurang Flutter bridge APIs are not pinned | Med | Low | Scaffold plain `dart:ffi` + JSON; document wrapping instead of guessing APIs |
| R13 | Migration parsing is pattern-based (no TS compiler) and misses unusual syntax | Med | Low | Output always compiles; unrecognised constructs are reported as notes or `TODO(migrate)` |
| R9 | `go.mod` floor is driven by dependency minimums (currently Go 1.26) | Med | Low | Track the floor in `go.mod`; policy is "current Go minus one" |

---

## 15. Phased roadmap

| Phase | Weeks | Scope | Exit criteria |
|---|---|---|---|
| 1 | 1–2 | Docs; workspace scaffold; `modkit`, `routing`, `gox`, `uow`, `observe` | `go build`, `go test ./pkg/...`, `garmi --help` |
| 2 | 3–6 | Workspace config/discovery/graph; scheduler + cache; executors; generators; CLI; `examples/hello` | graph validate, boundary lint, build, test, cache verify on example |
| 3 | 7–10 | AI manifest + adapters + packs; MCP server; `pkg/tsmap`; dev-serve | AI init/sync/doctor; MCP list_tools; typecheck; serve |
| 4 | 11–12 | `pkg/mobile`; mobile + migrate generators; `garmi mobile`; doctor; `examples/hello` mobile target | doctor mobile status; mobile-app scaffold builds; migrate fixture compiles; boundary lint passes |

---

## 16. Lessons applied

| Decision | Reference-framework evidence |
|---|---|
| Explicit `ModuleDef` with `Exports` | NestJS modules make encapsulation legible; Garmi keeps the shape and drops the decorators. Since ADR 0007 the shape is inferred into checked-in `module_gen.go` from conventions, so it stays explicit without being hand-written |
| Constructor injection, no reflection resolver | Spring/Nest runtime containers defer wiring errors to boot; Google Wire showed compile-time wiring works in Go |
| Standard library first (ADR 0009) | Every dependency is code to update and pass on to users; fx, gomock, testify, cobra, yaml.v3, Air and Scriggo each covered needs the standard library meets with a small Garmi package |
| `//go:route` tags + generated `RegisterRoutes` | .NET attribute routing is ergonomic; generating the registration avoids reflection on the request path, like minimal APIs |
| Explicit Unit of Work | Spring `@Transactional` proxies break on self-invocation and hide scope; explicit sessions make it visible |
| sqlc default | Compile-time SQL checking without reflection; ORMs remain opt-in for prototyping or graph-heavy domains |
| No `BaseRepository[T]` | Generic repositories in Java/.NET codebases accumulate leaky abstractions; Go proverb on copying vs dependency |
| `.gox` single-file pages | Vue SFC co-location; Next.js file-system routing |
| `.ts` templates typed from Go, on the native compiler (ADR 0008) | tRPC/OpenAPI codegen showed types generated from the server beat hand-kept client types; TypeScript's Go port removes the Node.js toolchain that a Go-first framework should not need |
| Islands over SPA hydration | Next.js/Astro experience: full hydration is the dominant cost of SSR frameworks |
| `go.work` as source of truth | Nx's `project.json` duplication of package-manager data drifts; Garmi reads Go's own file |
| Content-addressed cache + `cache verify` | Nx/Bazel caches are only as good as task hermeticity; verification makes defects visible |
| External `garmi-*` plugin binaries | kubectl/git plugin model; Go's `plugin` package is fragile across builds |
| One AI manifest, many adapters | Each AI tool has its own file layout; generating from one source prevents drift |
