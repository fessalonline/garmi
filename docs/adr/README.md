# Architecture Decision Records

An ADR records one significant decision: its context, the decision itself, and its consequences.
Architectural changes need an accepted ADR before implementation (see
[CONTRIBUTING.md](../../CONTRIBUTING.md)).

| # | Title | Status |
|---|---|---|
| [0001](0001-use-apache-2.0-license.md) | Use the Apache License 2.0 | Accepted |
| [0002](0002-use-dco-not-cla.md) | Use the DCO, not a CLA | Accepted |
| [0003](0003-vanity-import-path.md) | Use the vanity import path `garmi.dev/garmi` | Superseded by 0004 |
| [0004](0004-github-module-path.md) | Use the GitHub module path `github.com/fessalonline/garmi` | Accepted |
| [0005](0005-controller-rendered-views-and-resource-generator.md) | Controller-rendered views and the `garmi g resource` generator | Accepted |
| [0006](0006-middleware-config-and-adapter-generators.md) | Middleware, configuration and adapter generators | Accepted |
| [0007](0007-convention-inferred-modules-and-page-defaults.md) | Convention-inferred modules, generated constructors and page defaults | Accepted |
| [0008](0008-typescript-templates-on-the-native-compiler.md) | TypeScript templates on the native TypeScript 7.1 compiler, without Node.js | Accepted |
| [0009](0009-standard-library-first.md) | Standard library first: fewer third-party dependencies | Accepted |
| [0010](0010-garmi-owned-modules.md) | Garmi module family: separately versioned modules, organised like NestJS and Angular | Proposed (questions answered) |

## Writing a new ADR

Copy the template below to `NNNN-short-title.md`, using the next free number. Open a pull request
with the status **Proposed**. The Lead Maintainer accepts or rejects it, as set out in
[GOVERNANCE.md](../../GOVERNANCE.md). ADRs are never deleted. A replaced decision is marked
**Superseded by NNNN**.

```markdown
# NNNN. Title

## Status

Proposed | Accepted | Rejected | Superseded by NNNN (date)

## Context

What forces are at play, and what problem needs a decision.

## Decision

What we decided, stated in full sentences.

## Consequences

What becomes easier, what becomes harder, and what we must do as a result.
```
