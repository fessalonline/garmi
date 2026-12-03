# hello: Garmi example workspace

This workspace was generated with the `garmi` CLI and then edited by hand in a few places:
`apps/api/greetings/service.go` (and its test) now use `libs/shared`, `apps/api/project.yaml`
declares that dependency, and `apps/web/pages/stats.gox` is a hand-written `script: ts` page.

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
```

`/stats` is a TypeScript page. To type-check and serve it, install TypeScript 7.1 (`npm install
--save-dev typescript@^7.1`, which needs Node.js), then run `garmi run typecheck` and
`garmi run ssr`. The second command compiles it to `apps/web/dist/ssr/ts`. Until then, `/stats`
returns an error that says what to run, and the other pages work.

`go.work` uses `../..`, so the example builds against this checkout of Garmi. The api app needs a
database driver and `DATABASE_URL` at runtime. It builds and its tests pass without one.
