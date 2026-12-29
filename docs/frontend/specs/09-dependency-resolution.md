# 09 — Dependency Resolution

> **Status: design proposal** — see [`../README.md`](../README.md).

## Overview

Pure-Go dependency resolver. No `node_modules`. No npm. No `package.json` resolution.

## `gtx.mod`

```toml
# gtx.mod
module myapp

gtx_version = "0.1.0"

# Garmi packages are vendored into the binary.
# Their version always matches the binary's version.

# v2 only — third-party JS packages
[imports]
# "some-lib" = { path = "./vendor/some-lib" }
```

## `gtx.lock`

Auto-generated. Contains:

- Resolved module paths
- SHA-256 content hashes
- Version of `gtx` binary used
- Transitive imports

```toml
version = 1
gtx = "0.1.0"

[[package]]
name = "@garmi/core"
version = "0.1.0"
source = "binary"

[[package]]
name = "@garmi/ui"
version = "0.1.0"
source = "binary"

[[package]]
name = "myapp/lib/api"
source = "local"
hash = "sha256:7f8c..."

[[package]]
name = "myapp/lib/types"
source = "local"
hash = "sha256:a1b2..."
```

## Resolution algorithm

1. Read `gtx.mod` for module name and version
2. Walk imports in all `.gtx`, `.ts`, `.go` files
3. For `@garmi/*` and `github.com/fessalonline/garmi/pkg/gtx/...`: resolve from binary's vendored copy (version = binary version). Incompatible range → `GTX230`
4. For `lib/*`, `myapp/*`: resolve to local filesystem
5. For third-party (v2): resolve from `gtx.mod` `[imports]`
6. Write `gtx.lock`

## Cache layout

| Source | Location |
|---|---|
| `@garmi/*`, `github.com/fessalonline/garmi/pkg/gtx/...` | Embedded in binary via `//go:embed`. No cache. |
| `lib/*`, `myapp/*` | Read directly from disk. Hashed for change detection. |
| Third-party (v2) | `~/.gtx/cache/<sha256>/` — content-addressed |

## v1 scope

No third-party JS imports.

Allowed:

- `@garmi/core`
- `@garmi/ui`
- `@garmi/router`
- `@garmi/forms`
- `@garmi/design`
- `@garmi/gtx-runtime`
- `github.com/fessalonline/garmi/pkg/gtx`
- `github.com/fessalonline/garmi/pkg/gtx/router`
- `github.com/fessalonline/garmi/pkg/gtx/dom`
- `github.com/fessalonline/garmi/pkg/gtx/format`
- `github.com/fessalonline/garmi/pkg/gtx/forms`
- Local modules: `lib/*`, `myapp/*`
- Vendored `.js` files in `vendor/`

Rejected:

- `npm` package names (`react`, `lodash`, etc.)
- `node:` built-ins
- Any `package.json` import

Error: `GTX231` (import not found).

## v2 (deferred)

Third-party registry with:

- HTTPS fetch
- SHA-256 integrity verification
- Version resolution (semver)
- Content-addressed cache

Not needed for v1. Ship `.gtx` without it.

## Diagnostics

| Code | Meaning |
|---|---|
| `GTX230` | Garmi version mismatch (`gtx.mod` vs binary) |
| `GTX231` | Import not found |
| `GTX232` | Unresolved path |
