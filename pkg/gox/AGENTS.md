# AGENTS.md: pkg/gox (.gox templates)

Frontmatter contract. Unknown keys are errors, and omitted keys take these defaults:

```yaml
script: go        # go | ts (opt-in, goja runtime; never on performance-sensitive pages)
ssr: true
wasm: counter     # optional island name (a Go identifier)
layout: main      # optional; the layout places the page with {{ Content }}
platforms: [web]  # web | ios | android; mobile apps load only the pages that list them
```

- A `script: go` body is `html/template` (ADR 0009): `{{ .title }}`, `{{ if }}`, `{{ range }}`,
  `{{ with }}`, `{{ define }}`/`{{ block }}`, `{{/* comment */}}`. Scriggo syntax (`{% %}`,
  `{# #}`, `f(x)`, `m["k"]`) is a parse error that names the replacement. The `engine` key is
  an error too.
- `Globals` declare names: `(*T)(nil)` is a variable (`.name`), another non-func value a
  constant, a func value a function, `(*F)(nil)` with F a func type a per-render function
  (`island`, `Content`) supplied in the render vars.
- `HTML.Compile` type checks (`check.go`) and runs the escaper at startup, so a mistake stops
  the app with the .gox line and column. `HTML.Check` (build time) only parses: it has no
  declarations. Keep the reflect walk in `check.go` in step with text/template semantics.
- TypeScript appears only with `script: ts`, where `{{ }}` and `{% %}` hold TypeScript.
- Any parser or engine change comes with a golden test:
  `go test ./pkg/gox -run Golden -update`, followed by a review of the diff.
