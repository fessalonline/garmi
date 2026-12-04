---
name: garmi-ssr
description: Build and debug server-side rendering of .gox pages (html/template compilation and type checking, streaming, ssr-build manifest). Use when pages fail to compile or render, or when optimizing render performance.
---

# SSR

- `garmi run ssr [web-app]` parses every page with its layout as `html/template`, compiles
  `script: ts` pages, and writes `dist/ssr/manifest.json` (page, route, layout, island,
  compiled output).
- Templates compile and are type checked once at startup with the app's `Globals`; an
  unknown variable, field, method or template stops the app with the .gox line and column.
- Responses stream with `Transfer-Encoding: chunked`; keep expensive data loading in `Data`.
- Hot pages: keep templates simple and data precomputed in Go; for a page that needs more,
  render it from a Go handler.
