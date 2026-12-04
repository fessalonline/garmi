# Dependencies

Garmi uses the Go standard library first
([ADR 0009](adr/0009-standard-library-first.md)). A third-party module or tool is allowed only
when the standard library has no equivalent and a small Garmi package built on it would not do.
Every one that remains is listed here, with the reason and where it is used. Adding one needs an
issue and, if it changes the architecture, an ADR. Then it is added to this file in the same
change.

ADR 0009 is implemented step by step. This file shows the state of the
`adr-0009-steps-3-7` branch: steps 1 to 6 are done, and step 7 remains (see
[Remaining steps](#remaining-steps)).

## Go modules Garmi imports

| Module | Used for | Where | Why not the standard library | Status |
|---|---|---|---|---|
| `github.com/dop251/goja` | Running TypeScript templates (`.ts` and `script: ts` pages) | `pkg/gox` (`goja.go`, `tstemplate.go`) | The standard library has no JavaScript engine | Kept |
| `github.com/modelcontextprotocol/go-sdk` | The MCP server, `garmi ai mcp` | `internal/ai/mcp` | MCP compliance (protocol versions, sessions, schemas) is best left to the reference SDK | Kept |

Their own dependencies (`golang.org/x/sys`, `golang.org/x/text`, `github.com/google/jsonschema-go`
and others) are listed as indirect in `go.mod`. `go mod graph` shows which module needs each.

## Pinned tools

Tools are programs that Garmi runs; Garmi's packages never import them. Each is pinned to a
version in `internal/executors/tools.go` and installed on first use into the user tool cache
with `go install`. `garmi doctor` reports them.

| Tool | Used by | Why not the standard library | Status |
|---|---|---|---|
| TypeScript 7.1 compiler (`github.com/microsoft/TypeScript/tsc/cmd/tsc`) | `garmi run ssr`, `garmi run typecheck`, MCP `resolve_types` ([ADR 0008](adr/0008-typescript-templates-on-the-native-compiler.md)) | No TypeScript compiler in Go's standard library | Kept |
| gqlgen (`github.com/99designs/gqlgen`) | `garmi g graphql`, the `graphql-gen` executor | No GraphQL code generator | Kept |
| goimports (`golang.org/x/tools/cmd/goimports`) | `garmi fmt` | `go/format` formats code but cannot add or remove imports | Kept |

## What generated apps import

Apps created by `garmi g` import Garmi's `pkg/` packages and the standard library. Their
generated tests use only the `testing` package. Two optional generators bring in a module:

- `garmi g graphql` adds the gqlgen runtime (`github.com/99designs/gqlgen/graphql/handler`).
- A database driver is the app's choice. The generated note suggests
  `github.com/jackc/pgx/v5/stdlib` for PostgreSQL in `cmd/<app>/drivers.go`.

## Removed

| Removed | Replaced by | Step |
|---|---|---|
| `go.uber.org/fx` | `modkit.Lifecycle` on `os/signal`, `context` and `errors.Join`: hooks start in order, a failed start rolls back the started hooks, stop runs in reverse, `Run` waits for `SIGINT`/`SIGTERM` | 1 (618218d) |
| `go.uber.org/mock` | A hand-written `schedulertest.FakeExecutor` | 1 (618218d) |
| The `tool` block in `go.mod` (gqlgen, qtc, templ) | The pins in `internal/executors/tools.go`; `go.mod` lost 32 lines | 1 (618218d) |
| `github.com/stretchr/testify` | `internal/testkit/assert` and `internal/testkit/require`: the 29 assertions Garmi's tests use, with the same names | 2 (8a2ebf1) |
| `github.com/spf13/cobra` (with `pflag`, `mousetrap`) | `internal/cli/command` on `flag`: subcommands and aliases, flags before or after arguments, `-x` shorthands, persistent and required flags, argument checks, generated help and "did you mean" suggestions. `garmi completion` is dropped | 3 |
| `gopkg.in/yaml.v3` | `pkg/yaml`, a YAML subset with line and column on every node and error: block and flow mappings and sequences, plain and quoted scalars, comments; strict decoding (unknown and duplicate keys are errors), `UnmarshalYAML`, and `Marshal`, whose `garmi-ai.yaml` output matches yaml.v3's byte for byte. Anchors, aliases, tags, block scalars, multi-line scalars and multiple documents are errors. `garmi g graphql` and `g wasm-component` now add their task to `project.yaml` as one inserted line, keeping comments | 4 |
| Air (`github.com/air-verse/air`, pinned tool) | `garmi run serve` builds with `go build`, runs the app in its own process group, rebuilds on `.go` and `.sql` changes and restarts it (interrupt, then kill after 2 s). A failed build keeps the running app. Each start sends the browser `reload` once the app accepts connections | 5 |
| `github.com/open2b/scriggo` | `.gox` bodies are `html/template` (`pkg/gox/htmltemplate.go`). A Garmi checker (`pkg/gox/check.go`) walks the parse trees with the declared Go types, so an unknown variable, field, method or template still stops the app at startup with the `.gox` line and column. Pages render with contextual escaping, which also blocks `javascript:` URLs. Scriggo syntax is a parse error naming the replacement | 6 |
| qtc and templ (pinned tools), with the `engine:` frontmatter key | `html/template` for every `script: go` page; `engine:` is an error with a migration message | 6 |

## Remaining steps

These are the remaining steps of [ADR 0009](adr/0009-standard-library-first.md), one signed-off
commit each.

7. **Documentation.**
   - `project.md` §5–§7 and §9, the templates, MVC and API guides, `docs/architecture.md`,
     `docs/quickstart.md`, the README and the AI packs, all for the new `.gox` syntax and the
     removed tools.
   - This file, which ends with goja and the MCP SDK as the only imported modules.

Until step 7 lands, the [templates guide](site/guides/templates.html) still describes the
Scriggo syntax. `.gox` pages use `html/template`: `{{ .title }}`, `{{ if }}`, `{{ range }}`,
`{{ end }}`, `{{ Content }}` in layouts and `{{ island "counter" .state }}` for islands.
