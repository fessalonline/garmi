# Module registration: `garmi.dev/garmi`

Garmi's import path is the vanity path `garmi.dev/garmi`, which is independent of the code host.
The code lives at `https://github.com/fessalonline/garmi`. [ADR 0003](adr/0003-vanity-import-path.md)
explains why. This page explains how to set it up and how to release.

## 1. Domain and DNS

- Register **`garmi.dev`**. It has not been acquired yet, and it must be in place before `v0.1.0`
  is tagged. Turn on auto-renewal: if the domain lapses, `go get` breaks for every user who
  doesn't have the module cached.
- `.dev` is on the HSTS preload list, so the site **must** be served over HTTPS with a valid
  certificate. GitHub Pages, Cloudflare Pages and Netlify all provide one automatically.
- Point the apex `garmi.dev` at the static host: `A`/`AAAA` records, or `ALIAS` / `CNAME`
  flattening, as the host documents.

## 2. Serve the `go-import` meta tag

For `GET https://garmi.dev/garmi?go-get=1`, and for every subpath such as `/garmi/cmd/garmi` or
`/garmi/pkg/modkit`, serve an HTML page whose `<head>` contains:

```html
<meta name="go-import" content="garmi.dev/garmi git https://github.com/fessalonline/garmi">
<meta name="go-source" content="garmi.dev/garmi https://github.com/fessalonline/garmi https://github.com/fessalonline/garmi/tree/main{/dir} https://github.com/fessalonline/garmi/blob/main{/dir}/{file}#L{line}">
```

- `go-import` has three fields: the **import prefix** (exactly the module path), the VCS (`git`),
  and the **repository URL**. The prefix must match `go.mod`.
- `go-source` is optional. It lets pkg.go.dev link to source lines.
- The `go` command reads only the meta tags. To send browsers on to the docs, use a
  `<meta http-equiv="refresh">`, not an HTTP redirect, so the tags are still served.

A static host that cannot route subpaths can serve the same `index.html` under `garmi/`,
`garmi/cmd/garmi/` and so on. A catch-all rewrite rule (`/garmi/*` → `/garmi/index.html`) is
simpler. A minimal page:

```html
<!DOCTYPE html>
<html>
<head>
<meta name="go-import" content="garmi.dev/garmi git https://github.com/fessalonline/garmi">
<meta name="go-source" content="garmi.dev/garmi https://github.com/fessalonline/garmi https://github.com/fessalonline/garmi/tree/main{/dir} https://github.com/fessalonline/garmi/blob/main{/dir}/{file}#L{line}">
<meta http-equiv="refresh" content="0; url=https://pkg.go.dev/garmi.dev/garmi">
</head>
<body>Redirecting to <a href="https://pkg.go.dev/garmi.dev/garmi">the Garmi documentation</a>.</body>
</html>
```

Check it:

```sh
curl -s 'https://garmi.dev/garmi?go-get=1' | grep go-import
curl -s 'https://garmi.dev/garmi/cmd/garmi?go-get=1' | grep go-import
```

## 3. Repository requirements

- `go.mod` declares `module garmi.dev/garmi`, and every import and generator template uses it.
  `internal/generators/registry.go` writes `GarmiModule` into new workspaces.
- `LICENSE` (Apache-2.0) is at the repository root. pkg.go.dev shows documentation only for
  modules with a recognised licence.
- The repository is **public**. The proxy cannot fetch a private repository.

## 4. Register by tagging `v0.1.0`

There is no registration form: the first tag registers the module. Tag `v0.1.0` only when all of
these are true:

1. the repository is public;
2. `go.mod` declares `garmi.dev/garmi`;
3. `LICENSE` is present;
4. both `curl` checks above return the meta tag.

```sh
git tag -s v0.1.0 -m "v0.1.0"
git push origin v0.1.0
GOPROXY=https://proxy.golang.org go list -m garmi.dev/garmi@v0.1.0   # asks the proxy to fetch it
```

Then open `https://pkg.go.dev/garmi.dev/garmi@v0.1.0` and click **Request** if it is not listed
yet. Users can now install:

```sh
go install garmi.dev/garmi/cmd/garmi@latest
```

The proxy and the checksum database (`sum.golang.org`) keep every published version
permanently. **Never move or delete a pushed tag.** Fix mistakes with a new patch version, and
mark bad versions with a `retract` directive in `go.mod`.

## 5. Major versions

Go uses semantic import versioning. From v2, the module path gets a major-version suffix:

- `go.mod` becomes `module garmi.dev/garmi/v2`;
- every import becomes `garmi.dev/garmi/v2/...`, and so does `GarmiModule`;
- the CLI installs with `go install garmi.dev/garmi/v2/cmd/garmi@latest`;
- the same `go-import` tag keeps working, because the `/v2` suffix lives inside the repository
  (major-branch or major-subdirectory layout).

v0 and v1 need no suffix. Breaking changes are allowed in v0 minor releases.

## 6. Launch follow-ups (OpenSSF Scorecard)

The Scorecard workflow (`.github/workflows/scorecard.yml`) tracks the project's baseline score.
The launch covers the **License** and **Security-Policy** checks. These follow-ups remain:

- **Branch protection on `main`**: require pull requests, one approving review, and the `ci` and
  DCO status checks. Block force-pushes.
- **Signed releases**: sign tags (`git tag -s`) and attach signed artefacts, using Sigstore or
  cosign and SLSA provenance from a release workflow.
- **Pinned dependencies**: pin the actions in `ci.yml` to commit SHAs, as `scorecard.yml` and
  `dco.yml` already do.
- **DCO GitHub App**: install it from <https://github.com/apps/dco> and make it a required check.
- **Private vulnerability reporting**: turn it on under *Settings → Code security*. SECURITY.md
  relies on it.
