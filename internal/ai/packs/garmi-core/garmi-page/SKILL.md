---
name: garmi-page
description: Create or edit .gox pages and layouts (frontmatter, {% %} and {{ }} blocks, file-system routing, layouts). Use when building server-rendered pages in a Garmi web app.
---

# .gox pages

```gox
---
script: go          # go (default) | ts (opt-in, slower)
engine: scriggo     # scriggo (default) | quicktemplate | templ
ssr: true
layout: main        # layouts/main.gox, which calls {{ Content() }}
wasm: counter       # optional island
platforms: [web]
---
<h1>{{ title }}</h1>
{% for _, u := range users %}<li>{{ u.Name }}</li>{% end %}
{# comment #}
```

- Create: `garmi g page <path> -p <web-app>`. `pages/users/[id].gox` serves `/users/:id`;
  `index.gox` serves the directory path.
- Unknown frontmatter keys are errors. Variables must be declared in the app's `Globals`
  (`site.go`) and supplied per request by `Data`.
- Scriggo (default) escapes contextually. quicktemplate/templ pages are code-generated:
  run `garmi run ssr`; page `x-y.gox` becomes `XY(p XYProps)` and you write `XYProps`.
- Check: `garmi run typecheck` (parse + Scriggo syntax) and `garmi run ssr`.
- `script: ts` pages and `.ts` templates are opt-in and slower; see the garmi-ts-pages and
  garmi-ts-views skills if installed.
  Never use them on performance-sensitive pages.
