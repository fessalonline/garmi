---
name: garmi-ts-pages
description: Write opt-in TypeScript-mode .gox pages (script ts, goja runtime, TypeScript 7.1 type checking). Use only when a page must be written in TypeScript; never for performance-sensitive pages.
---

# TypeScript-mode pages (`script: ts`)

Slower than Go pages: every render runs JavaScript in goja. Opt-in only.

```gox
---
script: ts
layout: main
---
<script lang="ts">
interface Props { title: string; items: string[] }
const upper = (s: string): string => s.toUpperCase();
</script>
<h1>{{ upper(props.title) }}</h1>
{% for (const it of props.items) { %}<li>{{ it }}</li>{% } %}
{{ raw(trustedHtml) }}
```

- `{{ }}` and `{% %}` contain TypeScript; page data is `props` (typed by `interface Props`).
- Script blocks are module-level: they run once per VM, not per request.
- No `import` of runtime modules (goja has no module loader).
- `garmi run ssr` compiles the page with the native TypeScript 7.1 compiler to
  `dist/ssr/ts`; the runtime refuses stale JavaScript. `garmi run typecheck` reports errors
  at .gox line/column.
- No Node.js: the first `ssr`/`typecheck` builds the pinned compiler with `go install` (Go 1.27
  via `GOTOOLCHAIN=auto`). If it cannot, typecheck skips TypeScript with the reason, and
  `--no-typecheck` skips it explicitly.
