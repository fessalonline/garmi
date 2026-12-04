# hello: Garmi example workspace

To run it, install the CLI from the repository root (`go install ./cmd/garmi`, with
`$(go env GOPATH)/bin` on your `PATH`), then run `garmi run serve web` here and open
<http://localhost:8080>.

This workspace was generated with the `garmi` CLI and then edited by hand in a few places:
`apps/api/greetings/service.go` (and its test) now use `libs/shared`, `apps/api/project.yaml`
declares that dependency, `apps/web/pages/stats.gox` is a hand-written `script: ts` page, and
`apps/web/pages/hello-ts.ts` is a hand-written `.ts` template.
For the mobile target, `apps/web/site.go` puts `shared.Tagline()` into the page data (so
`apps/web/project.yaml` depends on `shared`), and `pages/index.gox` and `pages/about.gox` list
`platforms: [web, ios, android]`. The two composition roots (`apps/*/cmd/*/main.go` and
`config.go`) and the `orders` client in `apps/web` were brought up to date by hand when the
templates gained the `Env` external (ADR 0006). `apps/api/project.yaml` serves the api on port 8081, where the
web app's `orders` pages call it. When modules became inferable (ADR 0007), `apps/api/greetings`
lost its `module.go` and its field-assigning constructors: `garmi g wire` now writes its
`module_gen.go` and `new_gen.go`, and `//go:expose` on `Service` exports it. The other features
keep hand-written `module.go` files, so the example shows both styles; the web layouts also
dropped their default `ssr: true`.

```sh
garmi new hello --garmi-path ../..        # run from examples/
garmi g app api
garmi g app web --kind web
garmi g app shared --kind lib
garmi g module users -p api --with-repository
garmi g controller users -p api -m users
garmi g module greetings -p api
garmi g controller greetings -p api -m greetings
garmi g page about -p web
garmi g page 'users/[id]' -p web
garmi g migration create_users -p api
garmi g wire -p api
garmi g wire -p web
garmi mobile init mobile --web web --app-id dev.garmi.hello
garmi g resource orders -p api --web web
```

Checks (run from this directory):

```sh
garmi graph --validate
garmi lint boundaries
garmi run build
garmi run test
garmi run ssr
garmi run typecheck        # skips TypeScript with a message unless TypeScript 7.1 is installed
garmi cache verify
garmi run serve web        # dev server on http://localhost:8080 with live reload
garmi mobile dev           # mobile preview on http://localhost:8090 (mobile layout, mobile pages only)
garmi mobile doctor        # what the iOS / Android builds need on this machine
garmi mobile build --platform android    # or ios (macOS + Xcode); fails fast if a toolchain is missing
```

`apps/mobile` is a WebView app that shares the web app: it renders the web app's pages that list
`ios`/`android` in `apps/web/layouts/mobile.gox`, with the same page data, so `/` and `/about`
show the shared tagline and `/stats` (web only) is not part of the app. Its `android/` and `ios/`
folders are the native shells.

`/stats` is a TypeScript page. `garmi run typecheck` checks it and `garmi run ssr` compiles it to
`apps/web/dist/ssr/ts`, both with the native TypeScript 7.1 compiler, which the first run builds
with Go (no Node.js). Until then, `/stats`
returns an error that says what to run, and the other pages work.

`/hello-ts` is a `.ts` template (`apps/web/pages/hello-ts.ts`) inside the `.gox` main layout. Its
props are typed by `apps/web/pages/props.gen.ts`, which `garmi g wire -p web` generates from
`Globals` in `site.go`; `garmi run ssr` compiles it like `/stats`.

`/orders` on the web app is an MVC resource whose pages call the api's JSON `/orders`. To use it,
run the api with a database (`garmi run serve api`, on :8081) next to `garmi run serve web`.
Without the api, the rest of the web app works and `/orders` answers 500.

`go.work` uses `../..`, so the example builds against this checkout of Garmi. The api app needs a
database driver and `DATABASE_URL` at runtime. It builds and its tests pass without one.
