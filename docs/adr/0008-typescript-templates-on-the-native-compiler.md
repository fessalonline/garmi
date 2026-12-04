# 0008. TypeScript templates on the native TypeScript 7.1 compiler, without Node.js

## Status

Accepted (2026-12-04)

## Context

Garmi already has opt-in TypeScript: a `.gox` page with `script: ts` (§5, §7). It runs on goja,
a JavaScript engine written in Go, so serving those pages needs no Node.js. **Building and
checking them does.** `pkg/tsmap` embeds a Node.js helper (`helper.mjs`, run with `node -e`) that
drives the TypeScript 7.1 snapshot API (`typescript/sync`), found in a `node_modules`
`typescript@>=7.1` package. Without Node.js and that package, `garmi run typecheck` skips
TypeScript and `garmi run ssr` keeps old JavaScript (`ErrTsgoNotInstalled`). This has three
costs:

- A Go workspace needs Node.js and npm only to compile templates.
- The snapshot API is not stable (risk R1); the helper was verified against `7.1.0-beta` only.
- The page format is a hybrid: TypeScript inside `{{ }}` and `{% %}` of a `.gox` file. Editors
  and agents see neither valid HTML nor valid TypeScript, so Garmi has to generate a TypeScript
  module and map every position back (`GenerateTS`, `ToSource`).

TypeScript 7 is a port of the compiler to Go. We checked on 2026-12-04 that the 7.1 compiler
builds from source with the Go toolchain alone and works without Node.js:

| Check | Result |
|---|---|
| `go install github.com/microsoft/TypeScript/tsc/cmd/tsc@3e9236361fa97a9e6c685f4833ac457ae2d8c50a` (the `v7.1-beta` tag) | Builds in about a minute; one 40 MB binary |
| `tsc --version` | `Version 7.1.0-beta` |
| `tsc -p` on a `strict` project, `lib: ["es2017"]` | Emits CommonJS; the standard library declarations are embedded in the binary |
| A type error | `bad/products.ts(5,35): error TS2339: Property 'title' does not exist on type 'Product'.`, exit 1, nothing emitted (`noEmitOnError`) |
| Compiled output run in goja with an escaping `html` tag | Correct HTML; `<script>` in the data is escaped |

All of it ran with Node.js off `PATH`. The binary also has a standard LSP server
(`tsc --lsp --stdio`), whose protocol is documented, unlike the snapshot API.

Two facts constrain the design. The `v7.1-beta` tag is not a Go module version, because the
module (`github.com/microsoft/TypeScript/tsc`) lives in a subdirectory, so Go addresses it by
pseudo-version (`v0.0.0-20261019203854-3e9236361fa9`). And its `go.mod` requires **Go 1.27**,
while Garmi's floor is Go 1.26.

## Decision

### Templates as plain `.ts` files

A web app may write any page, view or layout as a `.ts` file next to its `.gox` files:

| Kind | Path | Routed |
|---|---|---|
| Page | `pages/**/*.ts` | By file path, as for `.gox`: `pages/users/[id].ts` → `GET /users/:id` |
| View | `views/<feature>/*.ts` | Rendered by a controller: `views.Render(w, r, "products/show", …)` |
| Layout | `layouts/**/*.ts` | Wraps pages and views, as for `.gox` |

A page and a view are each one TypeScript module whose default export renders it:

```ts
import { html, type SafeHTML } from "garmi";
import type { ShowProps } from "./props.gen";

export default function render(p: ShowProps): SafeHTML {
  return html`<h1>${p.product.name}</h1>
<p><a href="/products/${p.product.id}/edit">Edit</a></p>`;
}
```

- **Escaping.** `html` is a tagged template. It HTML-escapes every interpolated value, including
  `"` and `'`, so values are safe in text and in quoted attributes. A nested `html` result, or an
  array of them, is inserted as is. `raw(s)` marks trusted HTML, as in `script: ts` pages today.
  `url(s)` returns `s` only if its scheme is `http`, `https`, `mailto` or relative, and `#`
  otherwise. Interpolating into an unquoted attribute, a `<script>` or a `<style>` is not
  supported and is documented as unsafe.
- **Layouts** export `default function layout(p: LayoutProps, content: SafeHTML): SafeHTML`. A
  layout name resolves to `layouts/<name>.ts` or `layouts/<name>.gox`; both existing is an
  error. Lookup and defaults are those of ADR 0007: the page's folder, then `main`. A `.ts` page
  may use a `.gox` layout (through `Scriggo.CompileLayout`, as today), and a `.gox` page may use
  a `.ts` layout.
- **Page options**, the frontmatter of a `.gox` page, are an optional export:
  `export const page = { layout: "none", platforms: ["web", "ios"] } satisfies PageOptions;`.
  Its keys and defaults are those of `gox.Frontmatter`. `mvc.Load` reads it from the compiled
  module at startup.
- **Imports.** `"garmi"` (`html`, `raw`, `url` and the types) and relative imports of other `.ts`
  files in the app are allowed. Bare imports of npm packages are not: there is no `node_modules`,
  so the compiler reports them as unresolved.
- A route served by both a `.gox` and a `.ts` file is an error.

### Types come from Go

Pages and views get their data from Go, so their TypeScript types are generated from the Go
declarations that already exist. That keeps the contract of §6.1: a template that uses data the
Go side does not provide fails at build time.

- `garmi g wire` writes `views/<feature>/props.gen.ts` for every feature with a `ViewSet` and at
  least one `.ts` view. It holds one interface per Go type its `Vars` reach, plus one
  `<View>Props` per view, combining the app's globals with the set's variables. For the app's
  `site.Globals`, it writes `pages/props.gen.ts` (`PageProps`) when a `.ts` page or layout
  exists.
- The mapping follows `encoding/json`, because values cross into goja as JSON (below): field
  names come from `json` tags, `omitempty` makes a field optional, `time.Time` is a `string`,
  `[]byte` a `string`, maps with string keys are `Record<string, T>`, `any` is `unknown`, and
  pointers and slices allow `null`. A type with a `MarshalJSON` method, or a channel, func or
  complex value, is a `garmi g wire` error naming the field. Declare a view model type instead.
- `garmi lint boundaries` reports a stale `props.gen.ts`, like a stale `module_gen.go`.

### The compiler is a pinned Go tool

- `executors.ToolTsc = Tool{Binary: "tsc", Package: "github.com/microsoft/TypeScript/tsc/cmd/tsc",
  Version: "v0.0.0-20261019203854-3e9236361fa9"}` (TypeScript 7.1.0-beta). `Tool.Ensure`
  builds it into the user tool cache on first use with `go install`, as for `goimports`
  (ADR 0007). It is a tool, not an import: `go.mod` does not change.
- Garmi never runs a `tsc` found on `PATH`, because that is usually TypeScript 5 from npm.
  `GARMI_TSC` may point at another native build; Garmi uses it only if `--version` reports 7.1
  or later.
- Building needs Go 1.27, while Garmi's floor stays Go 1.26. The default `GOTOOLCHAIN=auto` makes
  `go install` download Go 1.27 by itself. If it cannot, the error is `ErrTscNotAvailable`, which
  names the Go version needed, and it ends with the same advice as today: `--no-typecheck`
  skips TypeScript checking.

### Build, check and serve

- **`garmi run ssr`** writes `dist/ts/tsconfig.json` (strict, `target: es2017`,
  `module: commonjs`, `lib: ["es2017"]`, `types: []`, `noEmitOnError`) and `dist/ts/garmi.d.ts`,
  then runs `tsc -p dist/ts/tsconfig.json --pretty false` once for the whole app. The output goes
  to `dist/ssr/ts/`, the directory `site.CompiledTS()` already serves. A manifest
  (`dist/ssr/ts/manifest.json`) records the SHA-256 of every source. `mvc.Load` rejects a missing
  or stale entry with `ErrTSNotCompiled`, as today, so outdated JavaScript never renders.
- **`garmi run typecheck`** runs the same project with `--noEmit` and parses the
  `file(line,col): error TSnnnn: message` lines. The compiler version is part of both tasks'
  cache keys.
- **`garmi run serve`** recompiles when a `.ts` file under `pages/`, `views/` or `layouts/`
  changes, then reloads the browser, as it does for islands.
- **Runtime.** The goja engine of `pkg/gox` runs the compiled modules from its VM pool. It gives
  each VM a `require` that resolves `"garmi"` and the app's own compiled modules, and nothing
  else. Values cross into a VM as JSON (`encoding/json`, then `JSON.parse`), so the generated
  types hold. This makes rendering slower than Scriggo, and §5 already says TypeScript pages are
  slower and not for hot pages.

### `script: ts` pages move to the same compiler; Node.js is no longer used

- `GenerateTS` keeps turning a `script: ts` page into a TypeScript module. The module is now
  written to `dist/ts/gox/<page>.gox.ts` and compiled in the same `tsc` run as the `.ts`
  templates. Diagnostics are mapped back to the `.gox` source with the existing mappings
  (`ToSource`).
- `pkg/tsmap` loses the Node.js helper, the `node_modules` lookup, the snapshot session and
  `ErrTsgoNotInstalled`. It keeps the diagnostic mapping, and it gains the `tsc` command and its
  diagnostic parser.
- The MCP tool `resolve_types` asks `tsc --lsp --stdio` for the hover type at a position. That is
  standard LSP. `typecheck_gox` uses the CLI path above.
- `garmi doctor` reports the cached TypeScript compiler and its version instead of Node.js and
  the `typescript` package.

### Generators

- `garmi g page <path> -p <web> --ts` writes `pages/<path>.ts`.
- `garmi g resource <name> -p <web> --ts` writes the views as `views/<name>/{index,show,form}.ts`.
  `garmi g wire` then writes `props.gen.ts`.
- `garmi g app <name> --kind=web --ts` writes `layouts/main.ts` and `pages/index.ts` instead of
  their `.gox` versions.

## Consequences

- A Garmi workspace needs only Go, Node.js included. The `script: ts` pages that need Node.js
  today no longer do.
- Templates in `.ts` files are plain TypeScript that editors, formatters and agents already
  understand. Errors point at the real file, line and column, with no position mapping.
- Template data is checked end to end. Go types generate TypeScript types, and the compiler checks
  the template against them. A mismatch fails `garmi run typecheck`, not a request.
- **TypeScript 7.1 is a beta.** The pin is a commit, not a release. Moving to 7.1.0 changes one
  line (`ToolTsc.Version`) once Microsoft tags the release. Each move is reviewed like a
  dependency upgrade.
- **The compiler build needs Go 1.27,** even though Garmi's floor stays Go 1.26. Garmi relies on
  `GOTOOLCHAIN=auto` to download it. A workspace pinned with `GOTOOLCHAIN=local` on Go 1.26 cannot
  compile TypeScript templates and gets `ErrTscNotAvailable`.
- The first `ssr` or `typecheck` run builds the compiler: about a minute and 40 MB in the tool
  cache. Later runs reuse it.
- **Escaping is weaker than Scriggo's.** The `html` tag escapes text and quoted attributes, but
  it does not understand context the way Scriggo's contextual autoescaping does. Templates must
  not interpolate into unquoted attributes, `<script>` or `<style>`. URLs go through `url()`.
  §5 and the guides say so.
- Rendering through goja and JSON is slower than Scriggo. `.ts` templates stay opt-in, and the
  default engine is unchanged.
- npm packages cannot be imported into templates. That is deliberate: templates render
  server-side data, and browser code belongs in islands.
- `project.md` changes:
  - §2: TypeScript 7.1 joins the pinned tools.
  - §5: `.ts` templates.
  - §7: rewritten for the native compiler.
  - §9: `--ts` flags.
  - The executor table: ssr and typecheck need `go` only.
  - Risk R1 is replaced by "TypeScript 7.1 is pinned to a beta commit".
- `docs/quickstart.md` and the guides drop the Node.js prerequisite for TypeScript.
- Implementation order: the compiler tool and the CLI check path; `script: ts` pages on it; `.ts`
  templates at runtime; `props.gen.ts`; generators; the LSP-based `resolve_types`; docs.
