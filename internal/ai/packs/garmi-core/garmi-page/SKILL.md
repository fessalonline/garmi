---
name: garmi-page
description: Create or edit .gox pages and layouts (frontmatter, html/template actions, file-system routing, layouts). Use when building server-rendered pages in a Garmi web app.
---

# .gox pages

```gox
---
script: go          # go (default) | ts (opt-in, slower)
ssr: true
layout: main        # layouts/main.gox, which places the page with {{ Content }}
wasm: counter       # optional island
platforms: [web]
---
<h1>{{ .title }}</h1>
{{ range .users }}<li>{{ .Name }}{{ if .Admin }} (admin){{ end }}</li>{{ else }}<p>No users.</p>{{ end }}
{{/* comment */}}
```

- Create: `garmi g page <path> -p <web-app>`. `pages/users/[id].gox` serves `/users/:id`;
  `index.gox` serves the directory path.
- The body is Go `html/template`, escaped by context. Functions take arguments without
  parentheses: `{{ if eq .form.ID 0 }}`, `{{ with index .form.Errors "name" }}{{ . }}{{ end }}`,
  `{{ if not .users }}` for an empty list. Put logic in Go, not in the template.
- Unknown frontmatter keys are errors. Variables must be declared in the app's `Globals`
  (`site.go`) and supplied per request by `Data`; an undeclared name or unknown field stops
  the app at startup with the .gox line and column.
- Check: `garmi run typecheck` (parse) and `garmi run ssr`; types are checked at startup.
- `script: ts` pages and `.ts` templates are opt-in and slower; see the garmi-ts-pages and
  garmi-ts-views skills if installed.
  Never use them on performance-sensitive pages.
