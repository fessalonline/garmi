# hello: Garmi example workspace

This workspace was generated with the `garmi` CLI and then edited in two places by hand:
`apps/api/greetings/service.go` (and its test) now use `libs/shared`, and `apps/api/project.yaml`
declares that dependency.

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
garmi run typecheck
garmi cache verify
```

`go.work` uses `../..`, so the example builds against this checkout of Garmi. The api app needs a
database driver and `DATABASE_URL` at runtime. It builds and its tests pass without one.
