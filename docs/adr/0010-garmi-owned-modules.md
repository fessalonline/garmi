# 0010. Garmi module family: separately versioned modules, organised like NestJS and Angular

## Status

Proposed (2026-12-04). Open questions answered 2026-12-04; ready to be accepted.

This ADR records the structure, the modules and an order of work. The seven open questions were
answered on 2026-12-04 (see [Decisions](#decisions)), and the proposal below reflects the
answers. Nothing here is implemented yet. Until the ADR is accepted and its first step lands,
ADR 0009 and the current layout (`pkg/`, `internal/`) stand.

## Context

ADR 0009 replaced third-party dependencies with small Garmi packages on the standard library. It
was completed on 2026-12-04 (commit 5f0740c). Its packages live inside the single module
`github.com/fessalonline/garmi`. They share its
version, and the ones under `internal/` cannot be used anywhere else. Every app that imports any
Garmi package also gets the CLI's dependencies (the MCP SDK, goja) in its module graph.

NestJS and Angular ship as families of packages (`@nestjs/*`, `@angular/*`) split by role:
- core
- common building blocks
- the HTTP or browser platform
- testing
- optional integrations
- tooling (CLI, build, schematics, architect, devkit)

**Versioning in each family:**
- **Angular releases all `@angular/*` packages together, under one version.**
- **NestJS releases its core packages together.** Its integrations (`@nestjs/jwt`,
  `@nestjs/swagger`, …) have their own versions.

**Versioning in Go needs no new tooling.**
- **Module path:** any directory with its own `go.mod` is a module with its own path.
- **Versions:** its versions are git tags prefixed with the directory, e.g. `jwt/v0.1.0`.
- **Local builds:** `go.work` builds the modules together during development.
- **Releasing together:** tagging several modules with the same version at once.

We compared the NestJS and Angular package lists with Garmi on 2026-12-04, and reviewed the
dependencies ADR 0009 kept. The results are in the tables below.

## Proposal

### 1. Three groups of modules

Every module has the path `github.com/fessalonline/garmi/<name>` and its own `go.mod`,
`README.md` and `CHANGELOG.md`.

| Group | Versioning | Counterpart |
|---|---|---|
| **Framework** | One shared version; all modules tagged together | `@angular/*`; NestJS core packages |
| **Integrations** | Each module has its own version | `@nestjs/jwt`, `@nestjs/swagger`, … |
| **Kit** | One module, its own version; tooling utilities only | `@angular-devkit/core` |

The root module `github.com/fessalonline/garmi` keeps only the examples and the documentation.
It is not an umbrella that requires the framework group: that would put every framework module,
and the CLI's dependencies, back into the module graph of any app that imports it.

Module names do not repeat a standard-library package an app imports next to them: the HTTP
module is `garmi/web` (not `http`, beside `net/http`), and the test helpers are `garmi/testkit`
(not `testing`). No import aliases are needed.

### 2. Rules proposed for every module

- **Versions:**
  - Every module starts at `v0.1.0`.
  - A module moves to `v1` once Garmi has used it through a release without changing its API.
  - From v2 on, the path takes a `/vN` suffix.
- **Imports, by group:**
  - `kit` imports only the standard library.
  - Framework modules import the standard library, `kit` and each other.
  - Integrations import the standard library, `kit` and the framework modules they extend.
  - Only `gox-ts` imports a third-party module (goja); see §6.
- **Tests:** use `testing` and `garmi/testkit`.
- **Publishing:**
  - Until a module's first tag is pushed, modules that need it reach it through `go.work` and a
    `replace` to its directory.
  - `replace` does not apply to programs that import Garmi, so a module is tagged and pushed
    before any release that depends on it.
  - A change across modules lands module by module, in dependency order.
- **Records:** `docs/dependencies.md` lists every module with its group and current version.

### 3. Framework group

| Module | From today's code | Role | NestJS / Angular counterpart |
|---|---|---|---|
| `garmi/core` | `pkg/modkit`; `pkg/yaml` as package `core/yaml` | ModuleDef, Registry, Lifecycle, constructor injection. `core/yaml` is the YAML subset that apps read at runtime (`.gox` frontmatter, config files): a `Node` tree with line and column, strict struct decoding, `UnmarshalYAML`, `Marshal`; it replaces yaml.v3 | `@nestjs/core`, `@angular/core` |
| `garmi/web` | `pkg/routing`, `pkg/mvc` | Router, middleware, guards, HTTP errors, JSON binding, controller-rendered views, static files with cache headers for hashed assets | `@nestjs/common`, `@angular/router`, `@nestjs/serve-static`, `@angular/platform-server` |
| `garmi/gox` | `pkg/gox` (without the goja part); `pkg/gox/check.go` as package `gox/check` | The `.gox` engine on `html/template`, layouts, islands, template functions (`date`, `number`, `currency`). `gox/check` type-checks templates at app startup against the data and function types, with positions (`text/template/parse`, `Tree.ErrorContext`, `reflect`) | `@angular/compiler`, `@angular/common`, `@angular/ssr`, `@angular/platform-browser`, `@angular/elements` |
| `garmi/data` | `pkg/uow` | Unit of Work and `uow.Session` on `database/sql` | `@nestjs/typeorm` |
| `garmi/config` | `pkg/config` | Env, dotenv, layered sources, secrets | `@nestjs/config` |
| `garmi/observe` | `pkg/observe` | `slog` logging. Proposed additions: `runtime/metrics` and `expvar` exposed in Prometheus text format, W3C `traceparent` propagation, `pprof` wiring. No OpenTelemetry SDK | `@nestjs/observe` |
| `garmi/testkit` | `internal/testkit` | `assert`, `require`, and a module test harness that builds a module graph with fakes; `httptest` helpers | `@nestjs/testing`, `@angular/core/testing` |
| `garmi/tsmap` | `pkg/tsmap` | LSP position mapping for templates | `@angular/language-service` |
| `garmi/cli` | `cmd/garmi`, `internal/cli` | The `garmi` command; installed as `github.com/fessalonline/garmi/cli/cmd/garmi` | `@nestjs/cli`, `@angular/cli`, `@angular-devkit/schematics-cli`, `@angular-devkit/architect-cli` |
| `garmi/schematics` | `internal/generators`, `internal/templates`, `internal/modinfer`, `internal/propsgen` | Generator engine (dry-run file tree, AST edits) and the built-in generator collection | `@angular-devkit/schematics`, `@schematics/angular`, `@nestjs/schematics` |
| `garmi/architect` | `internal/workspace`, `internal/scheduler`, `internal/lint`, `internal/doctor` | Workspace model, task graph, cache, boundary lint | `@angular-devkit/architect`, `@nestjs/devtools-integration` (module graph) |
| `garmi/build` | `internal/executors` | Executors: go-build, go-test, ssr, ts, typecheck, wasm, serve | `@angular/build`, `@angular-devkit/build-angular`, `@angular/compiler-cli` |

### 4. Kit

`garmi/kit` is one module of standard-library utilities for Garmi's tooling (the CLI, `build`,
`architect`) and for integrations that must not depend on the framework. Each utility is its own
package. ADR 0009 calls for most of them. A running app does not import `kit`.

Utilities that a running app needs live in the framework module that uses them instead: the YAML
subset in `core/yaml` and the template checker in `gox/check` (§3). That keeps `core` meaning
"the framework runtime", and a fix to a tooling utility does not bump `kit` users into a
framework release.

| Package | Replaces | Go provides | Garmi adds |
|---|---|---|---|
| `kit/command` (from `internal/cli/command`) | cobra, pflag, mousetrap | `flag.FlagSet`, `flag.Func` | Subcommands, flags after arguments, `-x`/`--long` pairs, persistent and required flags, argument checks, generated help, "did you mean" |
| `kit/glob` | — | `path.Match`, `filepath.Glob`, `fs.WalkDir` | `**`, `!` excludes, `dir/` prefixes, skipped directories |
| `kit/watch` | Part of Air | `os.Stat`, `time.Ticker`, `crypto/sha256` (no file-change notification API) | A portable polling watcher with debounce, and `Fingerprint` |
| `kit/proc` (from `internal/executors/devapp.go` and `proc_*.go`) | The rest of Air | `os/exec` (`Cmd.Cancel`, `WaitDelay`), `SysProcAttr` | Process groups on every OS; a supervisor that rebuilds and restarts, and keeps the old process when a build fails |
| `kit/imports` | goimports (pinned tool) | `go/parser`, `go/ast`, `go/format`, `ast.SortImports`, `go list` | Removing unused imports and adding missing ones; goimports grouping. Must match goimports v0.53.0 on the repository before it replaces it |
| `kit/jsonrpc` | Part of the MCP SDK | `encoding/json`, `bufio` | JSON-RPC 2.0 messages, batches, errors. In `kit` so that `garmi/mcp` needs no framework module |

The alternative considered was making the tooling packages `internal` packages of `cli`, `build`
and `architect`, one module fewer to version, or one module per utility. Neither was chosen:
`internal` makes them unusable outside Garmi, and sharing them was a goal of this plan; one module
per utility multiplies tags for packages that change together.

### 5. Integrations

Each integration has its own version. Each defines a port, and a standard-library adapter where
one is possible. Adapters that need a third-party client (Redis, Mongo, a message broker) stay the
app's choice, as database drivers are today. Priority is defined in §9: priorities 3 and 4 are
built only when Garmi's users ask for them.

| Module | Counterpart | Go provides | Garmi adds | Priority |
|---|---|---|---|---|
| `garmi/auth` | `@nestjs/authentication`, `@nestjs/authorization`, `@nestjs/passport` | `crypto/hmac`, `crypto/pbkdf2` (Go 1.24), `crypto/subtle`, `net/http` | Signed session cookies, password hashing, API keys; package `policy` (policy ports, guard middleware, 401/403 handling); package `oauth2` (authorization code with PKCE, OIDC, replacing `x/oauth2`) | 2 |
| `garmi/jwt` | `@nestjs/jwt` | `crypto/hmac`, `rsa`, `ecdsa`, `ed25519`, `encoding/json` | HS256, RS256, ES256, EdDSA; JWKS | 2 |
| `garmi/health` | `@nestjs/terminus` | `net/http`, `database/sql` (`PingContext`) | Liveness and readiness handlers; health checks | 2 |
| `garmi/ratelimit` | `@nestjs/throttler` | `sync`, `time` (`x/time/rate` is not stdlib) | Token-bucket middleware, store port | 2 |
| `garmi/forms` | `@angular/forms` | `net/url`, `http.CrossOriginProtection` (Go 1.25) | Binding form values into structs, validation through `Validate()` methods, field errors for views, CSRF protection | 2 |
| `garmi/openapi` | `@nestjs/swagger` | `encoding/json` | An OpenAPI 3.1 model and generator (today `garmi g wire` writes a skeleton). Swagger UI is JavaScript and stays out or optional | 2 |
| `garmi/cache` | `@nestjs/cache-manager` | `container/list`, `sync`, `time` | Cache port; in-memory LRU with TTL | 2 |
| `garmi/cron` | `@nestjs/schedule` | `time` | Cron expressions, intervals, one-off jobs, started and stopped by the Lifecycle. Named `cron` because `scheduler` is the task graph | 2 |
| `garmi/mail` | `@nestjs/mail` | `net/smtp`, `net/mail`, `mime/multipart` | Mailer port, SMTP adapter, `.gox` email templates | 2 |
| `garmi/cqrs` | `@nestjs/cqrs` | Generics, `context` | Commands, queries and events; see §7 | 3 |
| `garmi/resilience` | `@nestjs/resilience` | `context`, `time`, `sync` | Retry with backoff, circuit breaker, timeout, bulkhead | 3 |
| `garmi/outbox` | `@nestjs/outbox` | `database/sql` | Messages written in the same `uow.Session` transaction as the app's own writes, plus a dispatcher | 3 |
| `garmi/idempotency` | `@nestjs/idempotency` | `net/http`, `database/sql` | `Idempotency-Key` middleware; store port with SQL and in-memory adapters | 3 |
| `garmi/locks` | `@nestjs/locks` | `database/sql`, `sync` | Lock port; Postgres advisory-lock and in-memory adapters | 3 |
| `garmi/queue` | `@nestjs/bullmq`, `@nestjs/bull` | `database/sql` | Job queue port; Postgres (`FOR UPDATE SKIP LOCKED`) and in-memory adapters; retries and delays | 3 |
| `garmi/webhooks` | `@nestjs/webhooks` | `crypto/hmac`, `net/http` | Signing and verifying; outgoing delivery through `outbox` and `resilience` | 3 |
| `garmi/events` | `@nestjs/event-emitter` | Generics, `sync` | Typed in-process publish and subscribe | 3 |
| `garmi/httpclient` | `@nestjs/http-client`, `@nestjs/axios` | `net/http` | Base URL, JSON helpers, timeouts, retries through `resilience` | 3 |
| `garmi/i18n` | `nestjs-i18n`, `@angular/localize` | `encoding/json`, `net/http` (`x/text` is not stdlib) | Message catalogs, plural rules for the supported languages, Accept-Language parsing, a `t` template function | 4 |
| `garmi/storage` | `@nestjs/storage` | `os.Root` (Go 1.24), `io/fs`, `crypto/hmac` | File storage port; filesystem adapter; optional S3 adapter with SigV4 signing | 4 |
| `garmi/websocket` | `@nestjs/websockets`, `@nestjs/platform-ws` | `net/http` (`Hijacker`), `crypto/sha1`, `encoding/base64` (no WebSocket in stdlib; `x/net` is not stdlib) | RFC 6455 server and client; gateway handlers | 4 |
| `garmi/mcp` | `@nestjs/mcp` | `net/http`, `http.Flusher`, `kit/jsonrpc` | MCP initialization with version negotiation, `ping`, `tools/list` and `tools/call` with schemas from Go structs; stdio, streamable HTTP and in-memory transports; a test client. Replaces `github.com/modelcontextprotocol/go-sdk` and about 10 indirect modules | 1 |
| `garmi/mobile` | (Ionic, Capacitor) | — | `pkg/mobile`, moved | 1 |
| `garmi/gox-ts` | — | — | The `.ts` template runtime (`pkg/gox/goja.go`, `tstemplate.go`); the only module that imports goja | 1 |

### 6. Third-party code that stays

| Dependency | Where it would live | Why |
|---|---|---|
| `github.com/dop251/goja` | `garmi/gox-ts` only | No JavaScript engine in the standard library, and writing one is out of proportion. With this plan, only apps that use `.ts` templates have it in their module graph |
| TypeScript 7.1 compiler (pinned tool) | `garmi/build` | Its type checker cannot reasonably be reimplemented (ADR 0008) |
| gqlgen (pinned tool, runtime in generated apps) | `garmi/schematics` | Kept until a `garmi/graphql` module is planned in its own ADR |

### 7. `garmi/cqrs`

CQRS separates writes (commands) from reads (queries) and publishes domain events. It is the
pattern of `@nestjs/cqrs`. In Garmi it must follow the rules on explicit wiring: no runtime
container, and dependencies resolved through constructors.

**Proposed shape:**
- **Handlers:**
  - Handlers are typed with generics: `CommandHandler[C, R]` and `QueryHandler[Q, R]`. Events are
    `EventHandler[E]`.
  - Each handler is an ordinary struct, built by its constructor.
- **Buses:**
  - `CommandBus` and `QueryBus` map one message type to one handler. They are built in the
    composition root.
  - Registration is explicit. `garmi g wire` generates it from a `//go:handles` comment, as it
    does for routes today.
  - Unknown or duplicate registrations fail at startup, not on dispatch.
- **Dispatch:**
  - It is type-safe: `cqrs.Send[R](ctx, bus, cmd)` and `cqrs.Ask[R](ctx, bus, q)`.
  - The bus looks a handler up by the message's type. That is a map lookup, not dependency
    resolution.
- **Pipeline behaviours** are middleware around handlers:
  - logging through `observe`;
  - validation;
  - a transaction behaviour that opens a `uow.Session`, passes it explicitly and commits.
- **Events:**
  - In-process event handlers come from `garmi/events`.
  - Events that must survive a crash go through `garmi/outbox`.
  - Sagas are a later step, alongside `queue` and `outbox`.
- **Generators:** `garmi g command`, `garmi g query` and `garmi g event` would be added to
  `garmi/schematics`. These are proposed and do not exist today.

CQRS is opt-in. Plain services stay the default, and the boundary lint applies to handlers like
any other code.

A message bus fits Garmi's explicit style only in this shape: every handler is registered by
code `garmi g wire` generates, and a missing or duplicate handler stops the app at startup. A bus
that finds handlers at runtime (by reflection, scanning or a container) would break the rule on
explicit wiring and is not allowed. `garmi/cqrs` is priority 3, so it waits for demand (§9).

### 8. Not applicable to Garmi

These packages solve problems Garmi does not have, or belong to the browser or JavaScript
ecosystems:

- **NestJS:**
  - `@nestjs/mapped-types`: Go has no `Partial<T>`; generators write DTOs instead.
  - `@nestjs/mongoose`: no Mongo client in the standard library; an app writes its own adapter.
  - `@nestjs/apollo` and `@nestjs/mercurius`: GraphQL drivers.
  - `@nestjs/platform-socket.io`: a JavaScript protocol.
  - `@nestjs/mau`: a hosting platform.
- **Angular:**
  - `@angular/platform-browser-dynamic`: browser JIT.
  - `@angular/upgrade`: AngularJS migration. `garmi g migrate` covers porting.
  - `@angular/animations`: CSS animations.
  - The Material date adapters (`material-moment-adapter`, `material-luxon-adapter`,
    `material-date-fns-adapter`): Go has `time`.

### 9. Order of work

Each step is one signed-off commit.

| Priority | Work |
|---|---|
| 1 | Module layout and `go.work`. Move the existing code, which ADR 0009 already put on the standard library, into the framework group (with `core/yaml` and `gox/check`), `kit`, `mobile` and `gox-ts`, and rewrite the import paths in the example, the generator templates, the docs and the AI packs. Then replace the MCP SDK (`garmi/mcp`, `kit/jsonrpc`) and goimports (`kit/imports`) |
| 2 | Basics most apps need: `web` errors and guards, `auth`, `jwt`, `health`, `ratelimit`, `forms`, `openapi`, `cache`, `cron`, `mail` |
| 3 (on demand) | Application patterns and reliability: `cqrs`, `resilience`, `outbox`, `idempotency`, `locks`, `queue`, `webhooks`, `events`, `httpclient`. Built when Garmi's users ask for them; until then the ports leave room for community modules |
| 4 (on demand) | Reach: `i18n`, `storage`, `websocket`. Same rule as priority 3 |
| Deferred (no date) | Each needs its own ADR: `garmi/graphql` (replacing gqlgen), `microservices` (transports, with brokers as adapters), `workflows`, `ai` (an LLM client port), `pwa` (`@angular/service-worker`), `ui` (a `.gox` component library with ARIA, the counterpart of `@angular/material`, `cdk`, `aria`, `google-maps` and `youtube-player`) |
| Parked (no date) | `garmi/tsstrip`, which would strip TypeScript types so that rendering `.ts` templates no longer needs tsc. Whether rendering should work without tsc is undecided; until then ADR 0008 stands |

Each integration in priorities 2–4 gets a short design note (API, ports, adapters) before it is
built.

## Decisions

The open questions of the proposal were answered on 2026-12-04:

1. **Versioning:** the framework group shares one version, and all its modules are tagged
   together. Each integration has its own version, as in NestJS (§1).
2. **Kit:** the runtime utilities live in framework modules (`core/yaml`, `gox/check`), and one
   `garmi/kit` module holds the tooling utilities (§4). Not one module per utility, and not
   `internal` packages.
3. **Names that clash with the standard library:** `garmi/web` and `garmi/testkit`, so no import
   aliases are needed next to `net/http` and `testing` (§1, §3).
4. **The root module:** it keeps only the examples and the documentation. It is not an umbrella
   module (§1).
5. **CQRS:** it fits, but only with handlers registered by generated code and checked at
   startup. A bus that resolves handlers at runtime is not allowed (§7).
6. **Scope:** priority 2 is Garmi's job. Priorities 3 and 4 are built only when users ask for
   them (§9).
7. **GraphQL and tsc:** `garmi/graphql` stays deferred and `garmi/tsstrip` parked. Neither has a
   date, and neither blocks priority 1 (§9).

## Consequences if accepted

- **Smaller dependency graphs:**
  - An app requires only the modules it uses. It gets no CLI dependencies, and goja only with
    `.ts` templates.
  - No framework module has a third-party requirement.
  - The pinned tools drop to tsc and gqlgen.
- **Import paths change:** every import path in the example, the generator templates, the docs
  and the AI packs changes (for example `garmi/pkg/modkit` → `garmi/core`, `garmi/pkg/mvc` →
  `garmi/web`), as does the install path of the CLI.
- **Garmi owns more code:**
  - priority 1 adds about 2,500 lines beyond ADR 0009;
  - priority 2 adds an estimated 6,000–8,000 lines; priorities 3–4, if users ask for them,
    another 8,000–12,000; each module covered by tests.
- **Releasing gets harder:**
  - each module has its own tags, changelog and CI job;
  - modules are released in dependency order;
  - every exported API is a compatibility promise, which is why everything starts at v0.
- **Related ADRs:** ADR 0009 stays in force; this ADR changes where its packages live. ADR 0008
  stands; `garmi/tsstrip` is parked.
