# Garmi

Garmi is a Go-native full-stack framework and monorepo CLI. It gives Go teams enterprise
structure: explicit feature modules, server-rendered pages written in Go, an Nx-like task graph,
and built-in AI-agent integration. The build path does not need Node.js.

[![CI](https://github.com/fessalonline/garmi/actions/workflows/ci.yml/badge.svg)](https://github.com/fessalonline/garmi/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/fessalonline/garmi.svg)](https://pkg.go.dev/github.com/fessalonline/garmi)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/fessalonline/garmi/badge)](https://scorecard.dev/viewer/?uri=github.com/fessalonline/garmi)

## Why Garmi

Go is excellent for services, but large Go codebases tend to grow without structure. Teams
re-invent module layouts, dependency wiring and build orchestration. In JavaScript, Nx and NestJS
solve these problems; Go has no equivalent. Garmi fills that gap. It does not add runtime magic.

Design principles:

- **Explicit modules.** Each feature declares what it imports, provides and exports. Wiring is
  generated as plain constructor calls. There is no reflection and no runtime container.
- **Go as the template language.** Pages are `.gox` files: HTML with Go expressions, compiled and
  type-checked like the rest of your code.
- **No Node.js in the build path.** Building, testing, SSR and caching are all Go. TypeScript is
  opt-in for individual pages and compiled by the Go port of TypeScript 7.1.
- **Built for agents.** Workspaces ship skill packs and an MCP server, so AI coding tools follow
  the same rules as your team.

## Quick start

You need Go 1.26 or newer.

```sh
go install github.com/fessalonline/garmi/cmd/garmi@latest

garmi new my-workspace --ai=claude
cd my-workspace
garmi g app web --kind=web
(cd apps/web && go get github.com/fessalonline/garmi@latest)
garmi run serve web          # open http://localhost:8080
```

`go install` puts `garmi` in `$(go env GOBIN)`, or `$(go env GOPATH)/bin` when `GOBIN` is unset.
If your shell says `garmi: command not found`, that directory is not on your `PATH`:

```sh
echo 'export PATH="$PATH:$(go env GOPATH)/bin"' >> ~/.bashrc && source ~/.bashrc
```

Each new
app needs the Garmi module in its `go.mod`, which is what the `go get` line does; `garmi g app`
prints that reminder. The [quick start guide](docs/quickstart.md) has the details.

Edit `apps/web/pages/index.gox` and the browser reloads. Run `garmi run build` and
`garmi run test` to build and test every project, using cached results where nothing changed.

## Features

- **Module system**: `modkit.ModuleDef` with imports, providers, controllers and exports,
  inferred from the package by `garmi g wire` (or written by hand). The
  `garmi lint boundaries` command enforces them.
- **`.gox` templates**: Go's `html/template` with frontmatter and layouts, type checked
  against your Go types when the app starts, so a misspelled field stops startup with its
  line and column.
- **SSR, islands and WASM**: streaming server rendering, with interactive islands compiled by
  TinyGo.
- **Persistence**: sqlc by default (Ent and GORM are opt-in), with an explicit Unit of Work.
- **MVC resources**: `garmi g resource products -p web` generates a wired CRUD feature:
  repository, service, a controller that renders typed `.gox` views, forms with CSRF
  protection, a migration and tests. In an api app it generates a JSON API instead.
- **Nx-like CLI**: project graph, `affected`, a content-addressed task cache, and generators
  (`garmi g …`).
- **AI integration**: skill packs for Claude Code, Cursor, Copilot and Codex, plus an MCP server
  (`garmi ai mcp`).
- **Mobile**: share `.gox` pages with iOS and Android WebView apps (gomobile).

## A taste of the code

A feature module is just its behaviour (`apps/api/greetings`). `//go:expose` lets other
modules use the service:

```go
//go:expose
type Service struct{}

func (s *Service) Hello() string { return "hello from greetings" }
```

Its controller declares routes with a comment tag:

```go
type GreetingsController struct{ svc *Service }

//go:route GET /greetings
func (c *GreetingsController) Index(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintln(w, c.svc.Hello())
}
```

`garmi g wire` turns that into checked-in, explicit Go: the module's `ModuleDef`
(`module_gen.go`), the constructors (`new_gen.go`), the route registration and the
composition root. Nothing is resolved at runtime.

A page (`apps/web/pages/index.gox`), shared with the mobile apps:

```html
---
layout: main
platforms: [web, ios, android]
---
<h1>{{ .title }}</h1>
<p>{{ .tagline }}</p>
<p>Served by Garmi from <code>pages/index.gox</code> at {{ .path }}.</p>
```

The full example workspace is in [`examples/hello`](examples/hello).

## CLI reference

Every command also accepts `-h, --help`. `garmi <command> --help` prints the same detail as
this section.

### Global flags

| Flag | Description |
|---|---|
| `-C, --cwd <dir>` | Run as if `garmi` was started in `<dir>` (default `.`) |
| `-v, --version` | Print the version (`garmi dev` for a plain `go install` build) |

### Commands at a glance

| Command | Purpose |
|---|---|
| [`garmi new`](#garmi-new) | Create a workspace |
| [`garmi generate` (`g`)](#garmi-generate-g) | Run a code generator |
| [`garmi run`](#garmi-run) | Run a task across projects, with the cache |
| [`garmi fmt`](#garmi-fmt) | Format Go files and fix their imports |
| [`garmi lint boundaries`](#garmi-lint-boundaries) | Enforce module boundaries |
| [`garmi graph`](#garmi-graph) | Show or validate the project graph |
| [`garmi affected`](#garmi-affected) | List projects affected by a change |
| [`garmi list`](#garmi-list) | List projects, tasks and dependencies |
| [`garmi cache`](#garmi-cache) | Inspect, clean and verify the task cache |
| [`garmi doctor`](#garmi-doctor) | Check toolchain installations |
| [`garmi ai`](#garmi-ai) | Set up AI coding tools and serve MCP |
| [`garmi mobile`](#garmi-mobile) | Build, preview and run iOS and Android apps |
| [`garmi version`](#garmi-version) | Print version and build information |

### `garmi new`

`garmi new <directory> [flags]` creates a workspace: `garmi.yaml`, `go.work` and the folder
layout.

| Flag | Description |
|---|---|
| `--ai <targets>` | Comma-separated AI targets to set up: `claude,cursor,copilot,codex` |
| `--garmi-path <path>` | A local Garmi checkout to add to `go.work` |
| `--dry-run` | Print the files that would be written |

```sh
garmi new my-workspace
garmi new my-workspace --ai=claude,cursor,copilot,codex --garmi-path ../garmi
```

### `garmi generate` (`g`)

`garmi g <generator> [args] [flags]`. Every generator accepts these flags:

| Flag | Description |
|---|---|
| `--dry-run` | Print the files that would be written; write nothing |
| `--force` | Overwrite existing files that differ (without it, a differing file is a conflict) |

Generators that target a project also take `-p, --project <name>`, which defaults to the only
project in the workspace. Generators that target a feature module take `-m, --module <name>`.
After a generator writes Go files, it runs `goimports` on them if `goimports` is already
installed (see [`garmi fmt`](#garmi-fmt)).

#### Projects

| Generator | Flags | Creates |
|---|---|---|
| `app <name>` | `--kind api\|web\|lib` (default `api`), `--module-path <path>`, `--ts` | A project under `apps/<name>` (`libs/<name>` for `lib`), added to `go.work`. The default module path is `<workspace>/apps/<name>` or `<workspace>/libs/<name>`. `--ts` (web only) writes `layouts/main.ts` and `pages/index.ts`, TypeScript templates, instead of `.gox` |

#### Features and their pieces

| Generator | Flags | Creates |
|---|---|---|
| `module <name>` | `-p`, `--with-repository`, `--explicit` | A feature package whose module `garmi g wire` infers into `module_gen.go`. `--with-repository` adds a sqlc repository and a UnitOfWork-aware service. `--explicit` writes a hand-written `module.go` instead |
| `resource <name>` | `-p`, `--web <web-app>`, `--explicit`, `--ts` | A wired CRUD feature: MVC pages, forms and views in a web app, or a JSON API in an api app. `--web` (api target only) also generates pages in that web app that call the api. `--ts` writes the views as `.ts` templates. Runs `garmi g wire` itself, which writes their `props.gen.ts` types |
| `controller <name>` | `-p`, `-m` | A controller with `//go:route` handlers |
| `service <name>` | `-p`, `-m` | A service provider |
| `middleware <name>` | `-p`, `-m`, `--template basic\|guard\|recover` (default `basic`) | A provider with a `Wrap` method. `basic` runs code before and after the handler; `guard` checks a policy port (401/403 or a login redirect); `recover` turns panics into a logged 500. Attach it app-wide with `router.Use(...)` or per controller or route with `//go:use` |
| `config <module>` | `-p`, `--key NAME:type[=default]` (repeatable) | A module `Config` read from the app's `Env`. Types: `string`, `int`, `bool`, `duration`, `url`, `secret`. A key with no default is required |
| `adapter <name>` | `-p`, `-m`, `--port <Interface>`, `--http`, `--replace` | An adapter for a port, with method stubs and a test. The port is created in `domain.go` if the module lacks it. `--http` makes a JSON-over-HTTP client and adds `<NAME>_BASE_URL` and `<NAME>_TIMEOUT` to the module's `Config`. `--replace` swaps out the module's current provider of the port |
| `repository <module>` | `-p`, `--engine sqlc\|ent\|gorm` (default `sqlc`) | A repository adapter |
| `migration <name>` | `-p` | Timestamped up and down SQL migration files |

#### Wiring

| Generator | Flags | Creates |
|---|---|---|
| `wire` | `-p`, `--explain` | The app's `wire_gen.go` (explicit constructor calls), `routes_gen.go`, `openapi.json`, and, for every feature without a hand-written `module.go`, its `module_gen.go` and `new_gen.go`. `--explain` prints why each inferred entry was included |

#### Pages and the browser

| Generator | Flags | Creates |
|---|---|---|
| `page <path>` | `-p`, `--ts` | A `.gox` page in a web app, or a `.ts` page with `--ts` |
| `graphql <name>` | `-p` | A gqlgen schema, resolver, dataloaders, controller and TypeScript client types |
| `wasm-component <name>` | `-p` | A TinyGo WASM island in `islands/<name>` |

#### Mobile and interop

| Generator | Flags | Creates |
|---|---|---|
| `mobile-app <name>` | `--web <web-app>`, `--app-id <id>` (default `com.example.<name>`), `--module-path <path>` | A WebView app (Go plus iOS and Android shells). `--web` shares that web app's pages, layouts and page data |
| `mobile-lib <name>` | `--module-path <path>` | A Go library for native SwiftUI and Compose apps (gomobile bind) |
| `mobile-native <name>` | `--module-path <path>` | An **experimental** native GOX UI app (`.goxui`; needs the goxui compiler) |
| `interop-flutter <name>` | `--bridge ffi` (default), `--module-path <path>` | A Go bridge for Flutter (dart:ffi over a C shared library) |

#### Migrating from TypeScript

| Generator | Flags | Creates |
|---|---|---|
| `migrate <source-dir>` | `-p`, `--from nestjs\|express\|nextjs`, `--module <name>` | NestJS modules become `ModuleDef` packages, Express route handlers become controllers, and Next.js pages become `.gox` pages. `--module` (express only) names the module; it defaults to the source directory name. `<source-dir>` is relative to where `garmi` was started, not to `-C` |

```sh
garmi g module billing -p api --dry-run
garmi g controller invoices -p api -m billing
garmi g config billing -p api --key STRIPE_KEY:secret --key RETRIES:int=3
garmi g wire -p api --explain
```

### `garmi run`

`garmi run <task> [project...] [flags]` runs a task in every project that declares it in
`project.yaml`, or only in the projects listed. Tasks run after the tasks they `dependsOn`, in
topological order, in parallel, using the content-addressed cache. Typical tasks are `build`,
`test`, `ssr`, `graphql`, `typecheck` (Go, `.gox` and TypeScript), `wasm` and `serve`.

| Flag | Description |
|---|---|
| `--affected` | Only run in projects affected by changes since `--base` |
| `--base <ref>` | Base git ref for `--affected` (default `main`) |
| `--parallel <n>` | Maximum concurrent tasks (default: `parallel` in `garmi.yaml`; `auto` is the number of CPUs) |
| `--skip-cache` | Ignore cached results (results are still stored) |
| `--watch` | Re-run when project files change |
| `--no-typecheck` | Skip TypeScript checking, for example when TypeScript 7.1 is not installed |

```sh
garmi run build
garmi run test api --skip-cache
garmi run test --watch
garmi run build --affected --base main
garmi run serve web
```

### `garmi fmt`

`garmi fmt [flags]` runs `goimports` (pinned at `v0.53.0`) on the hand-written Go files of
every project. It skips files with a `Code generated … DO NOT EDIT.` header, as well as
`vendor`, `testdata`, `dist`, `node_modules` and folders whose name starts with `.` or `_`.
`goimports` runs from `PATH`, or is installed into the user cache on first use.

| Flag | Description |
|---|---|
| `-p, --project <name>` | Format only this project |
| `--check` | List the files that need formatting and exit non-zero, without writing |

### `garmi lint boundaries`

`garmi lint boundaries` parses every Go package in the workspace and rejects:

- use of a feature's symbols that its `ModuleDef` does not export;
- imports of another feature's implementation packages;
- features that use a module without listing it in `ModuleDef.Imports`;
- imports of any feature from `pkg/platform`;
- inferred modules whose `module_gen.go` or `new_gen.go` is missing or stale (run
  `garmi g wire`).

It has no flags.

### `garmi graph`

`garmi graph [flags]` prints the project graph declared in the `project.yaml` files, as ASCII
by default.

| Flag | Description |
|---|---|
| `--dot` | Print Graphviz DOT |
| `--json` | Print JSON |
| `--validate` | Also analyze `go list`, `go mod graph` and `package.json` dependencies; fail on cycles and on edges missing from `project.yaml` |

| Subcommand | Description |
|---|---|
| `garmi graph deps <project>` | List a project's transitive dependencies |
| `garmi graph rdeps <project>` | List the projects that transitively depend on a project |

### `garmi affected`

`garmi affected [flags]` diffs the working tree, untracked files included, against the merge
base of `--base` and `HEAD`. It maps the changed files to their projects and adds every
transitive dependent.

| Flag | Description |
|---|---|
| `--base <ref>` | Base git ref (default `main`) |
| `--explain` | Explain why each project is affected |
| `--json` | Print JSON |

### `garmi list`

`garmi list [--json]` lists the projects with their tasks and dependencies.

### `garmi cache`

| Subcommand | Description |
|---|---|
| `garmi cache stats` | Show the cache size and hit rate |
| `garmi cache clean` | Delete the local cache |
| `garmi cache verify [project...]` | Run the tasks, then re-run a sample of cached tasks with the cache bypassed and compare their outputs. Differences point to non-hermetic tasks: undeclared inputs or non-deterministic outputs |

`garmi cache verify` flags:

| Flag | Description |
|---|---|
| `--task <tasks>` | Tasks to verify (default: `build` and `test`) |
| `--sample <n>` | Number of cached tasks to re-run (`0` means all) |
| `--seed <n>` | Random seed for sampling (default `1`) |

### `garmi doctor`

`garmi doctor` checks the Go, git, TinyGo, gqlgen, TypeScript 7.1 compiler, sqlc and AI tool
installations. It has no flags.

### `garmi ai`

`garmi-ai.yaml` is the source manifest. `garmi ai sync` renders its packs, agents, rules and MCP
configuration into each target's native files and records them in `garmi-ai.lock`. Don't edit
those generated files by hand.

| Subcommand | Flags | Description |
|---|---|---|
| `garmi ai init` | `--targets claude,cursor,copilot,codex` (default: the manifest's, or all), `--packs <packs>` (default: the manifest's), `--force` | Create or update `garmi-ai.yaml` and write every target's files. `--force` overwrites files garmi did not write |
| `garmi ai sync` | `--check`, `--force` | Render the manifest into each target's files. `--check` reports drift and exits non-zero without writing (for CI) |
| `garmi ai add <pack>...` | | Add skill packs and sync |
| `garmi ai remove <pack>...` | | Remove skill packs and sync |
| `garmi ai status` | | Show targets, packs, agents, MCP transport and drift |
| `garmi ai doctor` | | Validate the manifest, skill and agent frontmatter, MCP configuration and drift |
| `garmi ai mcp` | `--http <addr>` | Run the MCP server: stdio by default, or listening on an address such as `127.0.0.1:7777`. Tools: `workspace_graph`, `affected_projects`, `task_runner` (declared tasks only), `cache_status`, `generator_invoke`, `typecheck_gox`, `resolve_types` |

Packs: `garmi-core`, `garmi-backend`, `garmi-frontend`, `garmi-devops`, `garmi-ts-templates`,
`garmi-mobile`.

```sh
garmi ai init --targets=claude,cursor,copilot,codex
garmi ai init --targets=claude --packs=garmi-core,garmi-ts-templates
garmi ai sync --check
```

### `garmi mobile`

Mobile apps are Go: the same `.gox` pages and feature modules as the web app, compiled for
`GOOS=ios` or `GOOS=android` with gomobile and served in-process to a native WebView.

| Subcommand | Flags | Description |
|---|---|---|
| `garmi mobile init <name>` | `--web <web-app>`, `--app-id <id>`, `--dry-run` | Create a mobile app; the same as `garmi g mobile-app` |
| `garmi mobile dev [project]` | | Preview the app in a desktop browser with live reload. Set `GARMI_MOBILE_PLATFORM=android` for Android pages |
| `garmi mobile build [project]` | `--platform ios\|android` | Build the iOS simulator app or the Android APK, after checking Xcode, or the Android SDK, NDK and JDK |
| `garmi mobile run [project]` | `--platform ios\|android`, `--no-build` | Build, install and launch on a booted iOS simulator or a connected Android device or emulator. `--no-build` installs the last build |
| `garmi mobile doctor` | `--platform ios\|android` | Check gomobile, Xcode, XcodeGen, signing, the Android SDK, NDK r26+ and JDK 11+. `--platform` checks only that platform |

```sh
garmi mobile init shop --web web --app-id com.acme.shop
garmi mobile build --platform android
garmi mobile run --platform ios shop
```

### `garmi version`

`garmi version` prints the version, commit, build date, Go version, OS and architecture.

## Documentation

- [Quick start guide](docs/quickstart.md)
- Guides (HTML, open in a browser): [Templates: .gox and TypeScript](docs/site/guides/templates.html),
  [Build an MVC app](docs/site/guides/mvc-app.html), [API + web app](docs/site/guides/api-and-web.html)
- [Architecture](docs/architecture.md), which summarises the handbook in [`project.md`](project.md)
- [Dependencies](docs/dependencies.md): the standard-library-first rule, every remaining
  third-party module and tool, and what ADR 0009 replaced
- [AI integration](docs/ai-integration.md)
- [Architecture Decision Records](docs/adr/)
- [`.gtx` frontend proposal](docs/frontend/README.md): a design for a future replacement of `.gox`;
  not implemented, and not accepted until an ADR says so
- [Launch checklist](docs/launch-checklist.md)
- [API reference on pkg.go.dev](https://pkg.go.dev/github.com/fessalonline/garmi)

## Versioning

Garmi follows semantic versioning. The module path is `github.com/fessalonline/garmi`. When v2
ships, the import path will become `github.com/fessalonline/garmi/v2`, as Go's semantic import
versioning requires, so upgrading will mean updating your imports.

## Security and project health

Report vulnerabilities privately, as described in [SECURITY.md](SECURITY.md). The
[OpenSSF Scorecard](https://scorecard.dev/viewer/?uri=github.com/fessalonline/garmi) runs weekly,
and we track its score as a baseline. The remaining launch steps, such as branch protection,
signed releases and tagging `v0.1.0`, are tracked in the [launch checklist](docs/launch-checklist.md).

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) first: every commit must be
signed off (`git commit -s`). The project follows the [Code of Conduct](CODE_OF_CONDUCT.md) and
the [governance model](GOVERNANCE.md). For help, see [SUPPORT.md](SUPPORT.md).

## License

- Code, including the CLI and the AI skill packs: [Apache License 2.0](LICENSE).
- Documentation: [Creative Commons Attribution 4.0 International](LICENSE-DOCS).

See [LICENSING-NOTICE.md](LICENSING-NOTICE.md) for what each covers.
