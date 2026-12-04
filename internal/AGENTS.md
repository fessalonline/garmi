# AGENTS.md: internal/ (the garmi CLI)

- `cli/`: the command tree (`cli/command` is the flag-based command layer). `workspace/`: `garmi.yaml`, `project.yaml`, the graph and `affected`.
  `scheduler/`: the task DAG and the content-addressed cache.
- `executors/`: each one checks its toolchain first and returns a named `Err…NotAvailable` or
  `Err…NotInstalled` error with an install hint. Never fake output. Build outputs must be
  deterministic, which is why go-build uses `-trimpath -buildvcs=false`, so that
  `garmi cache verify` stays clean.
- `modinfer/`: infers a feature's `ModuleDef` and field-assigning constructors (ADR 0007) for
  `garmi g wire` and `garmi lint boundaries`. Both must agree, so change it only with golden tests.
- `generators/`: templates live in `internal/templates/files` (embedded). Generated Go must
  compile, and the generator tests build it. The framework import path is the `GarmiModule`
  constant.
- `ai/`: skill packs in `ai/packs` (embedded, Apache-2.0), adapters for claude, cursor, copilot
  and codex, and the MCP server. `task_runner` rejects tasks a project does not declare.
- Never run `garmi ai sync` in this repository. It is for user workspaces, and this repository's
  AI files are written by hand.
- New CLI commands and generators are documented in `project.md` §9 and `CLAUDE.md`.
