# Dependencies

Garmi uses the Go standard library first
([ADR 0009](adr/0009-standard-library-first.md)). A third-party module or tool is allowed only
when the standard library has no equivalent and a small Garmi package built on it would not do.
Every one that remains is listed here, with the reason and where it is used. Adding one needs an
issue and, if it changes the architecture, an ADR. Then it is added to this file in the same
change.

ADR 0009 is implemented step by step. This file shows the state of the
`adr-0009-stdlib-first` branch: steps 1 and 2 are done, and steps 3 to 7 remain (see
[Remaining steps](#remaining-steps)).

## Go modules Garmi imports

| Module | Used for | Where | Why not the standard library | Status |
|---|---|---|---|---|
| `github.com/dop251/goja` | Running TypeScript templates (`.ts` and `script: ts` pages) | `pkg/gox` (`goja.go`, `tstemplate.go`) | The standard library has no JavaScript engine | Kept |
| `github.com/modelcontextprotocol/go-sdk` | The MCP server, `garmi ai mcp` | `internal/ai/mcp` | MCP compliance (protocol versions, sessions, schemas) is best left to the reference SDK | Kept |
| `github.com/open2b/scriggo` | The default `.gox` engine | `pkg/gox/scriggo.go`, `pkg/mvc` | `html/template` replaces it | To be replaced (step 6) |
| `github.com/spf13/cobra` (with `pflag`, `mousetrap`) | The `garmi` command tree | `internal/cli` | `flag` plus a small command layer | To be replaced (step 3) |
| `gopkg.in/yaml.v3` | `garmi.yaml`, `project.yaml`, `garmi-ai.yaml`, `.gox` frontmatter | `internal/workspace`, `internal/ai`, `pkg/gox`, `internal/generators`, `internal/executors` | A small YAML-subset parser in `pkg/yaml` | To be replaced (step 4) |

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
| Air (`github.com/air-verse/air`) | `garmi run serve` rebuilds and restarts the app | `os/exec` and the existing file watcher | To be replaced (step 5) |
| qtc (`github.com/valyala/quicktemplate/qtc`) | `.gox` pages with `engine: quicktemplate` | `html/template` | To be removed (step 6) |
| templ (`github.com/a-h/templ/cmd/templ`) | `.gox` pages with `engine: templ` | `html/template` | To be removed (step 6) |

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

## Remaining steps

These are the remaining steps of [ADR 0009](adr/0009-standard-library-first.md), one signed-off
commit each.

3. **Command layer on `flag` in place of cobra.** `internal/cli/command` has a cobra-shaped API
   (`Command`, `Use`, `Short`, `Long`, `Args`, `RunE`, `Flags()`, `PersistentFlags()`), so the
   command files change little.
   - Flags may come before or after arguments, `--` ends them, and `-x` shorthands work.
   - It generates help and checks arguments.
   - `garmi completion` is dropped.
4. **`pkg/yaml` in place of yaml.v3.** A YAML-subset parser with line and column in every error.
   - It handles block and flow mappings and lists, quoted and plain scalars, and comments.
   - It decodes into tagged structs strictly (unknown keys are errors) and encodes
     `garmi-ai.yaml`.
   - Anchors, aliases, tags, multi-line block scalars and multiple documents are rejected with a
     clear error.
5. **A built-in restart loop in `garmi run serve` in place of Air.**
   - It builds with `go build`, runs the app, watches `.go` and `.sql` files with the existing
     poller, rebuilds on a change, and restarts the app.
   - A failed build keeps the running app.
6. **`.gox` on `html/template` in place of Scriggo.** This is a breaking change to the template
   syntax.
   - Pages use `{{ .title }}`, `{{ if }}`, `{{ range }}` and `{{ end }}`. Layouts use
     `{{ Content }}`, and islands use `{{ island "counter" .state }}`.
   - A Garmi type checker keeps the startup check against the declared Go types.
   - `html/template` also blocks `javascript:` URLs.
   - The quicktemplate and templ engines and the `engine:` key are removed.
   - Every generator template, the example, the tests and the AI packs move to the new syntax.
7. **Documentation.**
   - `project.md` §5–§7 and §9, the templates, MVC and API guides, `docs/architecture.md`,
     `docs/quickstart.md`, the README and the AI packs, all for the new `.gox` syntax and the
     removed tools.
   - This file, which ends with goja and the MCP SDK as the only imported modules.

Until step 6 lands, `.gox` pages use the Scriggo syntax described in the
[templates guide](site/guides/templates.html).
