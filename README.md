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
  opt-in for individual pages.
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

`garmi` is installed in `$(go env GOPATH)/bin`, so add that directory to your `PATH`. Each new
app needs the Garmi module in its `go.mod`, which is what the `go get` line does; `garmi g app`
prints that reminder. The [quick start guide](docs/quickstart.md) has the details.

Edit `apps/web/pages/index.gox` and the browser reloads. Run `garmi run build` and
`garmi run test` to build and test every project, using cached results where nothing changed.

## Features

- **Module system**: `modkit.ModuleDef` with imports, providers, controllers and exports,
  inferred from the package by `garmi g wire` (or written by hand). The
  `garmi lint boundaries` command enforces them.
- **`.gox` templates**: Go expressions in HTML, layouts, and a choice of engine (scriggo,
  quicktemplate, templ).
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
<h1>{{ title }}</h1>
<p>{{ tagline }}</p>
<p>Served by Garmi from <code>pages/index.gox</code> at {{ path }}.</p>
```

The full example workspace is in [`examples/hello`](examples/hello).

## Documentation

- [Quick start guide](docs/quickstart.md)
- [Architecture](docs/architecture.md), which summarises the handbook in [`project.md`](project.md)
- [AI integration](docs/ai-integration.md)
- [Architecture Decision Records](docs/adr/)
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
