# .gox files

- Frontmatter keys: `script` (go | ts), `ssr`, `wasm` (Go identifier), `layout`, `platforms`
  (web | ios | android). Unknown keys, including the removed `engine`, are errors.
- Body (`script: go`): Go `html/template`. Variables are `{{ .title }}`; functions take
  arguments without parentheses (`{{ upper .title }}`, `{{ if eq .form.ID 0 }}`,
  `{{ index .form.Errors "name" }}`); blocks end with `{{ end }}`; comments are
  `{{/* … */}}`. `{% %}` and `{# #}` are errors.
- Every variable and function is declared in the app's `Globals` (or a `ViewSet`'s `Vars`);
  an unknown name, field or method stops the app at startup with the .gox line and column.
- TypeScript only with `script: ts`; never on performance-sensitive pages.
- Layouts place the page with `{{ Content }}`; pages may override the layout's `{{ block }}`s.
- Check with `garmi run typecheck`; build with `garmi run ssr`.
