---
name: garmi-ts-typecheck
description: Diagnose TypeScript errors in .gox pages and .ts files with the native TypeScript 7.1 compiler (garmi run typecheck, typecheck_gox MCP tool). Use when a script ts page fails to type-check.
---

# TypeScript checking

- `garmi run typecheck [project]` checks Go (`go vet`), every .gox file, and the TypeScript
  of `script: ts` pages plus standalone `.ts` files in one cached task.
- Errors read `pages/x.gox:12:7: error TS2322: ...`; "(in generated page code)" means the
  error is in scaffolding around your code, usually a missing `Props` field or a
  statement block that does not close.
- MCP: `typecheck_gox` returns the same diagnostics. `resolve_types` is unavailable until it
  moves to the compiler's language server.
- Missing compiler (`ErrTscNotAvailable`): it is built with `go install` on first use and needs
  Go 1.27 (`GOTOOLCHAIN` must not be `local`); `GARMI_TSC=<path>` names another 7.1+ build;
  skip with `--no-typecheck`. Never install TypeScript from npm for this.
