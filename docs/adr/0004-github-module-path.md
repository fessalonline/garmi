# 0004. Use the GitHub module path `github.com/fessalonline/garmi`

## Status

Accepted (2026-12-03). Supersedes [0003](0003-vanity-import-path.md).

## Context

[ADR 0003](0003-vanity-import-path.md) chose the vanity path `garmi.dev/garmi`. That path only
resolves while `garmi.dev` serves a `go-import` meta tag, and the domain has not been acquired.
Meanwhile the repository is public at `https://github.com/fessalonline/garmi`, and nobody can
`go install` or `go get` a module whose path does not resolve.

A module path is hard to change once versions are published: every importer has to rewrite its
imports. The cheapest moment to choose is before the first tag.

## Decision

- The module path is **`github.com/fessalonline/garmi`**. `go.mod` declares it, all imports use
  it, and the generators write it into new workspaces (`generators.GarmiModule`).
- The CLI installs with `go install github.com/fessalonline/garmi/cmd/garmi@latest`. Until the
  first tag, `@latest` resolves to a pseudo-version of `main`.
- The module is registered on pkg.go.dev by tagging `v0.1.0` (see
  [`docs/registration.md`](../registration.md)).
- Semantic import versioning applies: v2 and later live at `github.com/fessalonline/garmi/v2`.
- The vanity path is deferred, not abandoned. If `garmi.dev` is acquired, the switch happens at a
  major version (or before `v1.0.0`, while breaking changes are expected), with a new ADR.

## Consequences

- Install and import work today, with no domain to buy, renew or serve.
- Every import names one GitHub account. Moving the repository (to an organisation, another host
  or a foundation) relies on GitHub's redirect for old clones, but the module path itself would
  have to change, which is a breaking change for every user.
- Switching to `garmi.dev/garmi` later means a path change for every user; doing it before
  `v1.0.0` keeps the cost low.
