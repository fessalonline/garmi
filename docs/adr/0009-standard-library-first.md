# 0009. Standard library first: fewer third-party dependencies

## Status

Accepted (2026-12-04)

## Context

Garmi's rule so far was an *approved list* of third-party modules (`project.md` §2). The list
has grown to eight direct dependencies and, through the `tool` block in `go.mod`, about 40
indirect ones. Every one is code we did not write, must keep updated, and pass on to anyone who
imports `github.com/fessalonline/garmi`.

We audited each dependency on 2026-12-04 against what the Go standard library already provides:

| Dependency | Used for | Where | Standard library |
|---|---|---|---|
| `go.uber.org/fx` | ordered start/stop hooks, signal wait | `pkg/modkit/lifecycle.go` (1 file) | `os/signal`, `context`, `errors.Join` cover it |
| `go.uber.org/mock` | one generated mock | `internal/scheduler/schedulertest` | a hand-written fake |
| `github.com/stretchr/testify` | `assert`/`require` | 46 test files | `testing`; the helpers are short |
| `github.com/spf13/cobra` (+ `pflag`, `mousetrap`) | the `garmi` command tree | `internal/cli` (14 files) | `flag` parses flags; subcommands, help and argument checks are small |
| `gopkg.in/yaml.v3` | `garmi.yaml`, `project.yaml`, `garmi-ai.yaml`, `.gox` frontmatter | 6 files | none; Garmi's files use a small subset of YAML |
| `github.com/open2b/scriggo` | the default `.gox` engine | `pkg/gox`, `pkg/mvc` | `html/template`: contextual escaping, layouts through `template`/`block`, functions through `FuncMap` |
| `github.com/valyala/quicktemplate`, `github.com/a-h/templ` | the optional code-generating `.gox` engines (pinned tools) | `pkg/gox`, `ssr-build` | `html/template` |
| `github.com/air-verse/air` | rebuild and restart on `.go` changes (pinned tool) | `garmi run serve` | `os/exec` and the polling watcher `serve` already has |
| `github.com/modelcontextprotocol/go-sdk` | the MCP server | `internal/ai/mcp` | JSON-RPC over `encoding/json` is possible, but spec compliance is the SDK's job |
| `github.com/dop251/goja` | running TypeScript templates | `pkg/gox` | none: the standard library has no JavaScript engine |
| gqlgen (pinned tool, runtime in generated apps) | GraphQL code generation | `garmi g graphql` | none |
| goimports (pinned tool) | `garmi fmt` | `internal/fmt` | `go/format` formats, but cannot resolve imports |
| TypeScript 7.1 compiler (pinned tool) | `.ts` checking and compilation | ADR 0008 | none |

The `tool` block in `go.mod` (gqlgen, templ, qtc) duplicates `executors/tools.go`, which already
pins each tool's version and installs it on first use. It is the source of most indirect
requirements.

## Decision

**The standard library comes first.** A third-party module is allowed only when the standard
library has no equivalent and a small Garmi package would not do. Each one is listed, with its
reason and where it is used, in `docs/dependencies.md`; `project.md` §2 links to it.

1. **Removed, replaced by the standard library:**
   - `go.uber.org/fx`: `modkit.Lifecycle` runs hooks itself (start in order, roll back started
     hooks on failure, stop in reverse, wait for `SIGINT`/`SIGTERM` with `signal.NotifyContext`).
     Its API does not change.
   - `go.uber.org/mock`: a hand-written fake executor.
   - The `tool` block in `go.mod`: tools stay pinned in `executors/tools.go` only.
2. **Removed, replaced by small Garmi packages built on the standard library:**
   - `testify` → `internal/testkit`, with the `assert` and `require` functions the tests use
     (`Equal`, `NoError`, `ErrorContains`, `Contains`, `FileExists`, …) and the same names, so
     tests change only their imports. The table-driven test rule stays.
   - `cobra` → `internal/cli/command` on `flag`: subcommands, flags before or after arguments,
     one-letter shorthands (`-p`, `-C`), persistent flags, required flags, argument checks and
     generated help. Cobra's `garmi completion` command is dropped.
   - `yaml.v3` → `pkg/yaml`, a YAML subset: block and flow mappings and sequences, plain and
     quoted scalars, comments, and line and column in every error. Anchors, aliases, tags,
     multi-line block scalars and multiple documents are reported as unsupported. It is in
     `pkg/` because `pkg/gox` parses frontmatter and `pkg/` never imports `internal/`.
   - Air → `garmi run serve` rebuilds with `go build` and restarts the app itself when a `.go`
     file changes, using its existing watcher.
3. **`.gox` moves from Scriggo to `html/template`.** This is a breaking change to the template
   syntax:
   - Bodies use `html/template` actions: `{{ .title }}`, `{{ if }}`, `{{ else if }}`,
     `{{ range }}`, `{{ with }}`, `{{ end }}`, `{{/* comments */}}`, `{{ define }}` and
     `{{ template }}` for reusable pieces. The `{% %}` and `{# #}` blocks of Go-mode pages go
     away. Variables are fields of the data, `.title`. Helpers are `FuncMap` functions.
   - Layouts place the page with `{{ Content }}`. Islands are `{{ island "counter" .state }}`.
   - **Type checking is kept**: a Garmi checker walks the parse tree (`text/template/parse`) with
     the declared Go types (`Globals`, `ViewSet.Vars`) and reports unknown variables, fields,
     methods and functions at startup, with the `.gox` line and column, as today.
   - `html/template` also blocks unsafe URL schemes in attributes (`javascript:` becomes
     `#ZgotmplZ`), which Scriggo did not.
   - The `quicktemplate` and `templ` engines and the `engine:` frontmatter key are removed; an
     `engine:` key is an error that says how to migrate.
   - `script: ts` pages and `.ts` templates (ADR 0008) are unchanged.
4. **Kept, documented in `docs/dependencies.md`:** `github.com/dop251/goja` (TypeScript
   templates only), `github.com/modelcontextprotocol/go-sdk` (`garmi ai mcp`), and the pinned
   tools gqlgen, goimports and the TypeScript 7.1 compiler. Tools are installed on demand and are
   never imported by Garmi's packages.

Implementation is one signed-off commit per step: (1) fx, mock and the `tool` block; (2)
`testkit`; (3) the command layer; (4) `pkg/yaml`; (5) the built-in restart loop; (6) the
`html/template` engine, its checker, and the migration of every generator template, the
example, the tests and the AI packs; (7) `docs/dependencies.md`, `project.md`, the guides,
README, `AGENTS.md` and `CLAUDE.md`.

## Implementation status

Complete. [`docs/dependencies.md`](../dependencies.md) lists what remains and what was
replaced.

| Step | Change | State |
|---|---|---|
| 1 | fx, gomock and the `go.mod` `tool` block | Done (618218d) |
| 2 | `internal/testkit` replaces testify | Done (8a2ebf1) |
| 3 | Command layer on `flag` replaces cobra | Done (6a343bf) |
| 4 | `pkg/yaml` replaces yaml.v3 | Done (e597efa) |
| 5 | Built-in restart loop replaces Air | Done (552c85d) |
| 6 | `.gox` on `html/template`; quicktemplate and templ removed | Done (6c67cd5) |
| 7 | Documentation for steps 3–6 | Done |

## Consequences

- `go.mod` drops to two direct requirements (goja and the MCP SDK) and their dependencies.
  Garmi's users inherit only those.
- Existing `.gox` pages written for Scriggo must be rewritten. Garmi has not been released, so
  the cost falls on the example, the generators and the documentation, which this ADR updates.
- `.gox` loses Scriggo's Go statements in templates (`{% x := … %}`, closures, macros with
  typed parameters). Logic moves to Go: `FuncMap` helpers and view models.
- The quicktemplate and templ engines are gone. `html/template` renders from parsed templates
  without code generation, and pages that need more speed can be rendered by a Go handler.
- Garmi owns about 2,000 more lines (`testkit`, the command layer, `pkg/yaml`, the template
  checker, the restart loop), each limited to what Garmi uses and covered by tests.
- `garmi completion` is no longer available.
- `AGENTS.md` and `CLAUDE.md` drop the fx and testify rules; `project.md` §2 replaces the
  approved list with the standard-library-first rule and a link to `docs/dependencies.md`.
