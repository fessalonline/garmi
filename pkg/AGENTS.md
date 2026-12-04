# AGENTS.md: pkg/ (public framework packages)

The packages under `pkg/` are the public API on pkg.go.dev. Changing an exported identifier is a
breaking change.

- `pkg/` must never import `internal/`; only tests may import `internal/testkit`. `pkg/platform`
  must never import a feature.
- `modkit`: `ModuleDef{Imports, Providers, Controllers, Exports}`. `lifecycle.go` runs
  `modkit.Hook{OnStart, OnStop}` on the standard library (ADR 0009); it has no provider API.
- `routing`: `net/http` ServeMux. Routes come from `//go:route METHOD /path/:param` tags, and
  their middleware from `//go:use Type` on the controller type or method. Generated code
  registers both, with no reflection on requests.
- `uow`: repositories take a `uow.Session` argument. No ambient or proxy transactions.
- `mvc`: `.gox` pages become routes with streaming SSR. `mobile`: device `Capabilities` (callers
  handle `ErrCapabilityNotAvailable`), with build-tagged `ios.go`, `android.go` and `desktop.go`.
- `observe`: logging through `log/slog`. No `fmt.Println` in library code.
- `config`: settings come from a `Source` through a `Reader`. No struct tags, no reflection, and
  `Secret` values never print.
- `yaml`: the YAML subset Garmi's files use (ADR 0009), with line and column on every node and
  error. Unsupported YAML (anchors, tags, block scalars, multiple documents) is an error, never
  a silent fallback.
- Every exported identifier has a doc comment, and sentinel errors are exported `Err…` variables.
