# AI integration

Garmi workspaces are built to be edited by AI coding agents as well as by people. A single
manifest, `garmi-ai.yaml`, describes which tools you use and which knowledge packs they get.
`garmi ai sync` renders it into each tool's native files, and `garmi ai mcp` exposes the workspace
to agents as typed tools.

## The manifest

`garmi new <ws> --ai=claude,cursor` writes the manifest. `garmi ai init` does the same in an
existing workspace.

```yaml
version: 1
targets: [claude, cursor, copilot, codex]
packs:
  - garmi-core          # modules, controllers, pages, WASM, generators
  - garmi-backend       # GraphQL, MVC, testing, persistence
  - garmi-frontend      # SSR, islands, routing
  - garmi-devops        # affected, cache, deploy
  # - garmi-mobile      # shared pages, capabilities, builds, native options
  # - garmi-ts-templates  # opt-in: only with `script: ts` pages
agents:
  - garmi-backend-architect
  - garmi-frontend-builder
  - garmi-fullstack-feature
  - garmi-release-engineer
```

Packs contain skills (`SKILL.md` with a name and description), agent definitions and rules. They
are embedded in the `garmi` binary and licensed under Apache-2.0, so they can be reused in
commercial tools.

## Target adapters

| Target | Files written |
|---|---|
| Claude Code | `.claude/skills/<name>/SKILL.md`, `.claude/agents/<name>.md`, `.claude/rules/`, `CLAUDE.md` (imports `@AGENTS.md`), `.mcp.json` |
| Cursor | `.cursor/skills/` or `.agents/skills/`, `.cursor/agents/<name>.md`, `.cursor/rules/*.mdc`, `AGENTS.md`, `.cursor/mcp.json` |
| Copilot | `.github/agents/*.agent.md`, `.github/skills/` (only when neither Claude nor Codex is a target), `.github/copilot-instructions.md`, `.vscode/mcp.json` |
| Codex | `.agents/skills/<name>/SKILL.md`, `.codex/agents/<name>.toml`, `AGENTS.md`, `[mcp_servers.garmi]` in `.codex/config.toml` |

Skills are placed so that no tool loads the same skill twice when tools read each other's
directories. The general rules go in a managed block of `AGENTS.md`, which every target reads.
The rules for `.gox` files go to `.claude/rules/gox.md` and `.cursor/rules/gox.mdc`, scoped to
`**/*.gox`.

## Ownership and drift

Each generated unit is a **fragment** of one of these kinds:

- a whole file;
- a Markdown or TOML block between `garmi:ai:begin` and `garmi:ai:end` markers;
- one JSON key;
- one required line.

Everything outside a fragment belongs to you and is preserved. `garmi-ai.lock` records the path,
kind, target and SHA-256 of every fragment.

| State | Meaning | What `sync` does |
|---|---|---|
| `ok` | Disk matches the lock and the manifest | Nothing |
| `missing` | The fragment is not on disk | Writes it |
| `outdated` | Garmi or the manifest changed | Rewrites it |
| `modified` | The fragment was edited by hand | Overwrites it. Edit the manifest or the pack instead |
| `conflict` | A file Garmi did not write is in the way | Refuses, unless `--force` |
| `stale` | The fragment is no longer generated | Removes it, but keeps a hand-edited one and reports it |

## Commands

| Command | Purpose |
|---|---|
| `garmi ai init [--targets=…]` | Create or update the manifest, then sync |
| `garmi ai sync [--check]` | Render the files. `--check` exits non-zero on drift, for CI |
| `garmi ai add <pack>`, `garmi ai remove <pack>` | Change the pack list and sync |
| `garmi ai status` | Show the state of every fragment |
| `garmi ai doctor` | Validate the manifest, skill frontmatter, agents, MCP config, the `@AGENTS.md` import and drift |
| `garmi ai mcp [--http addr]` | Start the MCP server on stdio (default) or HTTP at `http://addr/mcp` |

## MCP server tools

| Tool | Purpose |
|---|---|
| `workspace_graph` | The project graph as JSON |
| `affected_projects` | Projects affected since a base ref, with reasons |
| `task_runner` | Runs a task. It **rejects any task not declared in the project's `project.yaml`** |
| `cache_status` | Cache statistics and per-task hits and misses |
| `generator_invoke` | Runs a `garmi g …` generator, with optional dry run |
| `typecheck_gox` | TypeScript diagnostics for `.gox` files, mapped to `.gox` lines and columns |
| `resolve_types` | The TypeScript type at a position in a `script: ts` `.gox` page or a `.ts` file, from the native compiler's language server (`tsc --lsp --stdio`) |

Agents can only run what the workspace declares. The MCP server never executes arbitrary shell
commands.

## Garmi's own repository

The Garmi repository writes its `AGENTS.md`, nested `AGENTS.md` files and `CLAUDE.md` by hand.
`garmi ai sync` is for user workspaces and must not be run here.

See also [`project.md` §12](../project.md#12-ai-integration).
