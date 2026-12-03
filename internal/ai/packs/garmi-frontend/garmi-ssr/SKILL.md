---
name: garmi-ssr
description: Build and debug server-side rendering of .gox pages (Scriggo precompilation, streaming, ssr-build manifest, quicktemplate/templ codegen). Use when pages fail to compile or render, or when optimizing render performance.
---

# SSR

- `garmi run ssr [web-app]` parses every page and layout, checks Scriggo syntax, runs
  qtc/templ for code-generated pages, transpiles `script: ts` pages, and writes
  `dist/ssr/manifest.json` (page, route, engine, layout, island, compiled output).
- Scriggo templates compile once at startup with the app's `Globals`; type errors surface
  at startup with the .gox line and column.
- Responses stream with `Transfer-Encoding: chunked`; keep expensive data loading in `Data`.
- Hot pages: switch `engine: quicktemplate` (fastest) and write `XYProps` for the
  generated `XY(p XYProps)` function.
