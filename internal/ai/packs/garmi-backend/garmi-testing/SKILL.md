---
name: garmi-testing
description: Write and run tests in a Garmi workspace (table-driven tests, the standard testing package, httptest, fake UnitOfWork, garmi run test, golden files). Use when adding tests or diagnosing failing tests.
---

# Testing

- Run: `garmi run test [project]` (cached; `--skip-cache` to force, `--watch` to re-run).
  Only affected projects: `garmi run test --affected --base main`.
- Style: table-driven tests with the standard `testing` package (`t.Fatalf` for preconditions,
  `t.Errorf` for checks), as the generated tests do. Add an assertion library only if the
  workspace already uses one.
- Services: construct them directly with fakes; there is no container to boot.
  For transactions, pass a fake `uow.UnitOfWork` or use `uow.Direct(db)`.
- Controllers: register routes on a `routing.Router` and drive it with `httptest`.
- Pages: `mvc.Load` the embedded files and request them through the router.
- Golden files live in `testdata/`; regenerate only with `-update` and review the diff.
- Fakes: hand-written structs that implement the port (a few lines each); no mock generator.
