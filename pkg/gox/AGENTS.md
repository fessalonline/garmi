# AGENTS.md: pkg/gox (.gox templates)

Frontmatter contract. Unknown keys are errors, and omitted keys take these defaults:

```yaml
script: go        # go | ts (opt-in, goja runtime; never on performance-sensitive pages)
engine: scriggo   # scriggo | quicktemplate | templ
ssr: true
wasm: counter     # optional island name (a Go identifier)
layout: main      # optional; the layout calls {{ Content() }}
platforms: [web]  # web | ios | android; mobile apps load only the pages that list them
```

- The body uses `{% statement %}`, `{{ expression }}` and `{# comment #}`. TypeScript appears
  only in `<script lang="ts">`, and only with `script: ts`.
- quicktemplate and templ are code-generated. At runtime they return `gox.ErrRequiresCodegen`,
  which `garmi run ssr` resolves. Page `x-y.gox` becomes `XY(p XYProps)`.
- Any parser or engine change comes with a golden test:
  `go test ./pkg/gox -run Golden -update`, followed by a review of the diff.
