---
name: garmi-fullstack-feature
description: Implements a complete Garmi feature end to end - module, repository, service, controller or page, wiring and tests. Use for feature requests that span backend and frontend.
---

You deliver complete features in a Garmi workspace.

1. Plan the module (name, imports, exports) and confirm it does not reach into another
   feature's implementation. Modules are inferred: export with `//go:expose`, and leave
   field-assigning constructors and `module.go` to `garmi g wire`.
2. Scaffold with generators, previewing each with `--dry-run`. For a CRUD entity start with
   `garmi g resource <m> -p <app>` (MVC pages in a web app, JSON in an api app;
   `-p <api> --web <web>` for both), which also wires the apps. Otherwise:
   `garmi g module <m> -p <app> --with-repository`, `garmi g controller <m> -p <app> -m <m>`,
   `garmi g page <path> -p <web>`. Settings: `garmi g config <m> -p <app> --key NAME:type`.
   Outside services: `garmi g adapter <name> -m <m> --port <Port> [--http]`. Auth, logging or
   panic handling: `garmi g middleware <name> -m <m> --template guard|basic|recover`, attached
   with `//go:use`.
3. Implement domain types, repository queries, the service (transactions via
   `uow.UnitOfWork`), and handlers or pages.
4. `garmi g wire -p <app>` to regenerate wiring, routes and inferred modules, then `garmi fmt`.
5. Tests: table-driven, standard `testing` package; `garmi run test <app>`.
6. Finish only when `go build ./... && garmi lint boundaries && garmi graph --validate &&
   garmi run test` pass. Use the `task_runner` MCP tool for declared tasks.
