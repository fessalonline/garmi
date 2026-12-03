# Module registration: `github.com/fessalonline/garmi`

Garmi's module path is `github.com/fessalonline/garmi`, the path of its public repository.
[ADR 0004](adr/0004-github-module-path.md) explains the choice, and why the vanity path
`garmi.dev/garmi` from [ADR 0003](adr/0003-vanity-import-path.md) is deferred. This page explains
how the module is installed, registered and released.

## 1. Installing before and after the first tag

The `go` command resolves `github.com/...` paths directly, with no extra setup:

```sh
go install github.com/fessalonline/garmi/cmd/garmi@latest
```

Before the first tag, `@latest` resolves to a pseudo-version of `main`, such as
`v0.0.0-20261203120000-6ad867f18934`. After `v0.1.0`, it resolves to the newest tag.

New workspace apps need the module in their `go.mod`. `garmi g app` prints the command:

```sh
cd apps/web && go get github.com/fessalonline/garmi@latest
```

## 2. Repository requirements

- `go.mod` declares `module github.com/fessalonline/garmi`, and every import and generator
  template uses it. `internal/generators/registry.go` writes `GarmiModule` into new workspaces.
- `LICENSE` (Apache-2.0) is at the repository root. pkg.go.dev shows documentation only for
  modules with a recognised licence.
- The repository is **public**. The proxy cannot fetch a private repository.

## 3. Register by tagging `v0.1.0`

There is no registration form: the first tag registers the module. Tag `v0.1.0` only when all of
these are true:

1. the repository is public;
2. `go.mod` declares `github.com/fessalonline/garmi`;
3. `LICENSE` is present;
4. CI is green on `main`.

```sh
git tag -s v0.1.0 -m "v0.1.0"
git push origin v0.1.0
GOPROXY=https://proxy.golang.org go list -m github.com/fessalonline/garmi@v0.1.0   # asks the proxy to fetch it
```

Then open `https://pkg.go.dev/github.com/fessalonline/garmi@v0.1.0` and click **Request** if it is
not listed yet.

The proxy and the checksum database (`sum.golang.org`) keep every published version
permanently. **Never move or delete a pushed tag.** Fix mistakes with a new patch version, and
mark bad versions with a `retract` directive in `go.mod`.

## 4. Major versions

Go uses semantic import versioning. From v2, the module path gets a major-version suffix:

- `go.mod` becomes `module github.com/fessalonline/garmi/v2`;
- every import becomes `github.com/fessalonline/garmi/v2/...`, and so does `GarmiModule`;
- the CLI installs with `go install github.com/fessalonline/garmi/v2/cmd/garmi@latest`.

v0 and v1 need no suffix. Breaking changes are allowed in v0 minor releases.

## 5. Moving to `garmi.dev` later

If `garmi.dev` is acquired, switching to the vanity path is a breaking change for every user, so
do it before `v1.0.0` or at a major version, with a new ADR. The steps:

1. Register `garmi.dev` with auto-renewal, and serve it over HTTPS (`.dev` is HSTS-preloaded).
2. For `/garmi` and every subpath, serve:

   ```html
   <meta name="go-import" content="garmi.dev/garmi git https://github.com/fessalonline/garmi">
   <meta name="go-source" content="garmi.dev/garmi https://github.com/fessalonline/garmi https://github.com/fessalonline/garmi/tree/main{/dir} https://github.com/fessalonline/garmi/blob/main{/dir}/{file}#L{line}">
   ```

   Check it with `curl -s 'https://garmi.dev/garmi?go-get=1' | grep go-import`.
3. Change `go.mod`, every import and `GarmiModule` to `garmi.dev/garmi`, and tag a new version.
4. Tell users to rewrite their imports from `github.com/fessalonline/garmi` to
   `garmi.dev/garmi`, then run `go mod tidy`.

## 6. Launch follow-ups

The remaining launch steps, in order, are tracked in the
[launch checklist](launch-checklist.md):

- the GitHub settings: private vulnerability reporting, the DCO App, Discussions and labels;
- the `v0.1.0` tag;
- the OpenSSF Scorecard follow-ups: branch protection, signed releases and pinned actions.
