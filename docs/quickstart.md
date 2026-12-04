# Quick start

This guide takes you from nothing to a workspace with a web app, an API with a feature module,
cached builds and AI-agent support. It takes about ten minutes.

## 1. Install

You need **Go 1.26 or newer** and **git**.

```sh
go install github.com/fessalonline/garmi/cmd/garmi@latest
garmi version
garmi doctor
```

`go install` puts `garmi` in `$(go env GOPATH)/bin`, usually `~/go/bin`. If your shell answers
`garmi: command not found`, add that directory to `PATH`, for example in `~/.bashrc`:

```sh
export PATH="$PATH:$(go env GOPATH)/bin"
```

To work on Garmi itself, or to build against a local copy, install from a clone instead and pass
`--garmi-path` to `garmi new` (step 2), so the workspace's `go.work` uses that clone:

```sh
git clone https://github.com/fessalonline/garmi
cd garmi && go install ./cmd/garmi
```

`garmi doctor` lists the optional toolchains: TinyGo for WASM islands, the native TypeScript 7.1
compiler for TypeScript pages (built with Go on first use, no Node.js), and gomobile, Xcode and the Android SDK for mobile. You don't need any of them
for this guide.

## 2. Create a workspace

```sh
garmi new my-workspace --ai=claude
cd my-workspace
```

You get `garmi.yaml`, a `go.work`, an `apps/` directory, and the AI files for Claude Code
(`garmi-ai.yaml`, `CLAUDE.md`, `AGENTS.md`, `.claude/`). Use `--ai=claude,cursor,copilot,codex`
to target more tools, or leave the flag out.

## 3. Add a web app and see a page

```sh
garmi g app web --kind=web
(cd apps/web && go get github.com/fessalonline/garmi@latest)
garmi run serve web
```

The `go get` adds the Garmi module to the app's `go.mod`; `garmi g app` prints it as a reminder.
Skip it if you created the workspace with `--garmi-path`.

The first run installs the pinned Air live-reloader into Garmi's cache directory
(`~/.cache/garmi/tools` on Linux), so it needs the network once; later runs work offline.
Open <http://localhost:8080>. `garmi run serve` rebuilds on change and reloads the browser. Add a
page in another terminal:

```sh
garmi g page about -p web
```

Then open <http://localhost:8080/about>. Pages are `.gox` files: YAML frontmatter followed by
HTML with Go expressions:

```html
---
layout: main
---
<h1>{{ title }}</h1>
<p>Served by Garmi from <code>pages/index.gox</code> at {{ path }}.</p>
```

Stop the server with Ctrl+C.

## 4. Add an API with a feature module

```sh
garmi g app api                          # --kind=api is the default
(cd apps/api && go get github.com/fessalonline/garmi@latest)
garmi g module greetings -p api          # add --with-repository for a sqlc repository and UoW service
garmi g controller hello -p api -m greetings
garmi g wire -p api
```

The controller declares its route with a comment tag:

```go
//go:route GET /hello
func (c *HelloController) Index(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintln(w, c.svc.Hello())
}
```

`garmi g wire` reads the modules and tags and writes `apps/api/cmd/api/wire_gen.go`. That file is
plain constructor calls and route registration. There is no reflection, so you can read it and
step through it in a debugger.

Run the API on another port, so it doesn't clash with the web app:

```sh
garmi run build api
ADDR=:8081 ./apps/api/dist/api
curl localhost:8081/hello
```

## 5. Build a resource (MVC)

One command generates a complete, wired CRUD feature. In a web app it is MVC: a repository and
service (the model), a controller, and typed `.gox` views:

```sh
garmi g resource products -p web
```

This creates `apps/web/products/` (module, sqlc repository, service, controller, tests),
`apps/web/views/products/{index,show,form}.gox`, and a migration, then runs `garmi g wire`. The
controller serves `/products`, `/products/new`, `/products/:id` and `/products/:id/edit`; forms
POST, redirect on success, and re-render with errors on invalid input.

The web app now needs a database: apply `apps/web/migrations/*_create_products.up.sql`, import a
driver in `apps/web/cmd/web/drivers.go` (for example `import _ "github.com/jackc/pgx/v5/stdlib"`),
and start it with `GARMI_DB_DRIVER` and `DATABASE_URL` set. Without them it stops with
`Externals.Work (uow.UnitOfWork) is nil; it is needed by products.NewService`.

In an api app the same command generates a JSON API instead. To keep the data in the api and
give the web app pages that call it, generate both at once:

```sh
garmi g resource orders -p api --web web
```

The web app's `orders` module then talks to the api over HTTP (`API_URL`, default
`http://localhost:8081`) and holds no database code.

## 6. Build, test and check the workspace

```sh
garmi list                 # projects and their tasks
garmi run build            # every project, in dependency order, with caching
garmi run test
garmi run build            # again: everything now comes from the cache
garmi lint boundaries      # modules use only each other's Exports
garmi graph                # the project graph (also --dot or --json)
```

Once the workspace is a git repository with commits, Garmi can limit work to what a change
touches:

```sh
garmi affected --base=main --explain
garmi run test --affected --base main
```

## 7. Work with AI agents

If you passed `--ai`, the agent files are already in place. The commands are:

```sh
garmi ai status            # what is generated, and whether anything drifted
garmi ai add garmi-mobile  # add a skill pack
garmi ai mcp               # MCP server: graph, affected, tasks, generators, .gox typechecking
```

Change `garmi-ai.yaml`, not the generated files, then run `garmi ai sync`. See
[AI integration](ai-integration.md).

## 8. Optional extras

| Want | Run |
|---|---|
| An interactive WASM island | `garmi g wasm-component counter -p web`, then `garmi run wasm` (needs TinyGo) |
| A GraphQL API | `garmi g graphql catalog -p api`, then `garmi run graphql api` |
| A database migration | `garmi g migration create_users -p api` |
| A mobile app sharing your pages | `garmi mobile init mobile --web web --app-id com.example.app`, then `garmi mobile doctor` |
| A port of an existing NestJS, Express or Next.js app | `garmi g migrate ./old-app --from=nestjs -p api` |

## Next steps

- [Architecture](architecture.md): the module system, DI, persistence, SSR and the task graph.
- [`examples/hello`](../examples/hello): a complete workspace with an API, a web app, a shared
  library and a mobile app.
- [API reference](https://pkg.go.dev/github.com/fessalonline/garmi).
