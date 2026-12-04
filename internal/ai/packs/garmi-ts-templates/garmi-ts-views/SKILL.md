---
name: garmi-ts-views
description: Write .ts pages, views and layouts in a Garmi web app (TypeScript templates on the native TypeScript 7.1 compiler and goja, typed from Go through props.gen.ts). Use when a page, view or layout is a .ts file or the user asks for TypeScript templates.
---

# TypeScript templates (`.ts` pages, views and layouts)

A `.ts` file in `pages/`, `views/` or `layouts/` is a template: its default export renders it.
Slower than Go templates (every render runs JavaScript in goja); opt-in.

```ts
import { html, url, type PageOptions, type SafeHTML } from "garmi";
import type { ShowProps } from "./props.gen";

export const page = { layout: "main" } satisfies PageOptions; // pages only; optional

export default function render(p: ShowProps): SafeHTML {
  return html`<h1>${p.product.name}</h1>
<a href="${url(p.product.link)}">Open</a>
<ul>${p.tags.map((t) => html`<li>${t}</li>`)}</ul>`;
}
```

- Layouts: `export default function layout(p: PageProps, content: SafeHTML): SafeHTML`.
  A `.ts` page may use a `.gox` layout and the reverse. A name defined in both languages is
  an error.
- Escaping: `html` escapes every value for text and quoted attributes. Never interpolate into
  unquoted attributes, `<script>` or `<style>`. `raw(s)` only for trusted HTML; `url(s)` for
  links (unsafe schemes become `#`). SafeHTML cannot be forged from JSON data.
- Imports: only `"garmi"` and relative `.ts` files. No npm packages, no Node APIs, no DOM.
- Props: Go values cross as JSON (`json` tags apply, functions are dropped). Types come from
  `props.gen.ts`, written by `garmi g wire -p <app>` from the ViewSet `Vars` (views) and
  `Globals` (pages, layouts). Never edit `*.gen.ts`; change the Go type and rerun wire.
  `garmi lint boundaries` reports stale files.
- Generate: `garmi g app <name> --kind=web --ts`, `garmi g page <path> -p <app> --ts`,
  `garmi g resource <name> -p <app> --ts`.
- Build: `garmi run ssr` compiles to `dist/ssr/ts` (with a manifest; edited sources are
  refused until recompiled); `garmi run serve` recompiles on change. Tests that render `.ts`
  templates pass `CompiledTS` to `mvc.Load` and need `garmi run ssr` first.
- Check: `garmi run typecheck` reports `views/x/show.ts:5:29: error TS…`. The compiler is
  built with `go install` on first use (Go 1.27 via `GOTOOLCHAIN=auto`); no Node.js.
  `ErrTscNotAvailable` means it could not be built: report it, never fake output.
