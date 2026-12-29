# 13 — Diagnostics Catalog

> **Status: design proposal** — see [`../README.md`](../README.md).

## Severity levels

- **error** — blocks compilation
- **warning** — compiles but indicates a bug or style issue

## File discovery & tag resolution (`GTX001`–`GTX010`)

| Code | Severity | Meaning |
|---|---|---|
| `GTX001` | error | Duplicate component tag at the same platform precedence |
| `GTX002` | error | Platform override interface mismatch |
| `GTX003` | error | File extension not `.gtx` |
| `GTX004` | error | File name invalid (not kebab-case) |
| `GTX005` | warning | Empty component file |

## Envelope (`GTX-SYN-*`)

| Code | Severity | Meaning |
|---|---|---|
| `GTX-SYN-001` | error | Section out of canonical order (auto-fixable) |
| `GTX-SYN-002` | error | Duplicate section |
| `GTX-SYN-003` | error | Missing `<template>` |
| `GTX-SYN-004` | error | Two `<script>` sections |
| `GTX-SYN-005` | error | Content for a named slot not wrapped in `<yield-group $"name">` |
| `GTX-SYN-006` | error | `<yield-group>` used on a component that defines no named slots |

## Structural (`GTX101`–`GTX111`)

| Code | Severity | Meaning |
|---|---|---|
| `GTX101` | error | `class` declaration in TS script |
| `GTX102` | error | Reactive struct in Go script |
| `GTX103` | error | `this.` or method receiver |
| `GTX104` | error | Missing `()` (TS) or `.Get()` (Go) on reactive identifier in template |
| `GTX105` | error | `<yield />` arity or positioning violation: children passed to a closed component, more children than slots, or mixed numbered/named positioning |
| `GTX106` | error | Missing `track` on `@for` |
| `GTX107` | error | Required input (`input.required` / `gtx.InputRequired`) not supplied at a call site |
| `GTX108` | error | Scoped yield param count or binding mismatch (also between a platform override and its default) |
| `GTX109` | error | `@yield` references outer scope |
| `GTX110` | error | Component tag or route page not found |
| `GTX111` | error | Web-only HTML tag in `--mode=mobile` without a `.android.gtx` / `.ios.gtx` override |

## Lifecycle & template scope (`GTX201`–`GTX215`)

| Code | Severity | Meaning |
|---|---|---|
| `GTX201` | error | `func init()` in Go script |
| `GTX202` | error | Template references an identifier that is not a top-level declaration (including wrong casing) |
| `GTX203` | error | Two-way binding on non-signal |
| `GTX210` | error | Style `type` not `css` |
| `GTX211` | error | `:global(...)` in scoped style |
| `GTX212` | error | Third-party `@import` in style |
| `GTX213` | error | `server:only` on TS component |
| `GTX214` | error | `client:only` on server-required page |
| `GTX215` | error | Conflicting hydration directives |

## Script and template rules

| Code | Severity | Meaning |
|---|---|---|
| `GTX-TS-010` | error | Write to an input in a TS script |
| `GTX-GO-010` | error | Write to an input in a Go script |
| `GTX-TPL-020` | error | Kebab-case component tag in a template (use PascalCase) |
| `GTX-TPL-042` | warning | Side effect inside `{{ expr }}` |

## Go→JS transpiler (`GTX220`–`GTX225`)

| Code | Severity | Meaning |
|---|---|---|
| `GTX220` | error | Goroutine / channel / `select` in Go client script |
| `GTX221` | error | `reflect` / `unsafe` in Go client script |
| `GTX222` | error | Server-only stdlib import in Go client script |
| `GTX223` | error | `fmt.Print*` in Go client script |
| `GTX224` | error | Unsupported generic pattern |
| `GTX225` | error | Unresolvable method call |

## Dependency resolution (`GTX230`–`GTX232`)

| Code | Severity | Meaning |
|---|---|---|
| `GTX230` | error | Garmi version mismatch (`gtx.mod` vs binary) |
| `GTX231` | error | Import not found |
| `GTX232` | error | Unresolved path |

## Meta & style warnings

| Code | Severity | Meaning |
|---|---|---|
| `GTX-META-001` | warning | Empty `<meta>` block |
| `GTX-META-002` | error | Unknown `<meta>` field |
| `GTX-META-003` | error | Type mismatch in `<meta>` |
| `GTX-STY-010` | warning | Global style in component |
| `GTX-STY-020` | warning | Unknown design token |
| `GTX-STY-041` | error | `>>>` / `/deep/` |
| `GTX-STY-050` | warning | Excessive inline styles |
| `GTX-STY-060` | warning | Unsupported CSS property in mobile mode |

## Bundling & asset emission (`GTX250`–`GTX270`)

| Code | Severity | Meaning |
|---|---|---|
| `GTX250` | error | Bundling failure |
| `GTX251` | error | Asset manifest conflict |
| `GTX260` | error | esbuild transform error |
| `GTX261` | error | tsgo type error |

## Deferred

Route validation codes beyond `GTX110`, and diagnostics for the server state serialization contract, are deferred ([17-backend-boundary.md](17-backend-boundary.md)).

## Diagnostic payload schema

Every diagnostic is emitted in the shape defined in [10-mcp-server.md](10-mcp-server.md) and [`../schemas/diagnostic.schema.json`](../schemas/diagnostic.schema.json):

```json
{
  "code": "GTX104",
  "severity": "error",
  "message": "...",
  "file": "...",
  "span": { "startLine": 0, "startCol": 0, "endLine": 0, "endCol": 0 },
  "rule": "...",
  "fix": { "type": "patch", "unifiedDiff": "..." },
  "confidence": 0.99
}
```
