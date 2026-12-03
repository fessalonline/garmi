---
name: garmi-ts-typecheck
description: Diagnose TypeScript errors in .gox pages and .ts files with the TypeScript 7.1 content mapper (garmi run typecheck, typecheck_gox and resolve_types MCP tools). Use when a script ts page fails to type-check.
---

# TypeScript checking

- `garmi run typecheck [project]` checks Go (`go vet`), every .gox file, and the TypeScript
  of `script: ts` pages plus standalone `.ts` files in one cached task.
- Errors read `pages/x.gox:12:7: error TS2322: ...`; "(in generated page code)" means the
  error is in scaffolding around your code, usually a missing `Props` field or a
  statement block that does not close.
- MCP: `typecheck_gox` returns the same diagnostics; `resolve_types` returns the type at a
  .gox line and column.
- Missing toolchain: `npm install --save-dev typescript@^7.1` (Node.js required), or
  `GARMI_TYPESCRIPT=<dir>`; skip with `--no-typecheck`.
