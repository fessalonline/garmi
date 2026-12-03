# 0003. Use the vanity import path `garmi.dev/garmi`

## Status

Superseded by [0004](0004-github-module-path.md) (2026-12-03). `garmi.dev` was not acquired
before the code was published, so the module path is `github.com/fessalonline/garmi` for now.

## Context

A Go module path appears in every import statement of every user's code, in generated code, and
in `go install` commands. Before launch, the module was `github.com/mfessal/garmi`. That ties
every import to one GitHub account and one host. Moving the repository, for example to a GitHub
organisation, another host or a foundation, would then force a breaking import-path change on
every user.

Go supports **vanity import paths**. The `go` command fetches `https://<path>?go-get=1` and reads
a `<meta name="go-import">` tag that points to the real repository. The module proxy and
pkg.go.dev resolve the same way.

## Decision

- The module path is **`garmi.dev/garmi`**. `go.mod` declares it, all imports use it, and the
  generators write it into new workspaces (`generators.GarmiModule`).
- `garmi.dev` serves this tag for `/garmi` and every subpath:

  ```html
  <meta name="go-import" content="garmi.dev/garmi git https://github.com/fessalonline/garmi">
  ```

  It also serves a `go-source` tag. The setup is in [`docs/registration.md`](../registration.md).
- The CLI installs with `go install garmi.dev/garmi/cmd/garmi@latest`.
- The module is registered by tagging `v0.1.0`. That happens only once:
  - the repository is public;
  - `go.mod` declares `garmi.dev/garmi`;
  - `LICENSE` is present;
  - `GOPROXY=https://proxy.golang.org go list -m garmi.dev/garmi@v0.1.0` resolves.
- Garmi follows semantic import versioning. v2 and later live at `garmi.dev/garmi/v2`, and
  `go.mod` must declare the matching path.

## Consequences

- Moving the code host means changing one line, the `go-import` tag. No user import changes.
- The project depends on `garmi.dev`. The domain must be acquired before `v0.1.0`, renewed
  indefinitely, and served over HTTPS. If it lapses, `go get` breaks for users who don't have
  the module cached. Keep auto-renewal on.
- The module proxy caches published versions permanently, so a version can never be moved or
  re-tagged.

**Plan for moving the code host:**

1. Push the full history to the new host.
2. Change the `go-import` (and `go-source`) URLs on `garmi.dev`.
3. Confirm the change with `curl 'https://garmi.dev/garmi?go-get=1'` and
   `GOPROXY=direct go list -m garmi.dev/garmi@latest`.
4. Archive the old repository with a pointer to the new one.
5. Update the badges and links in the README.

No release or import changes are needed.
