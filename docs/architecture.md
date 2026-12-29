# Architecture

The full architecture handbook is [`project.md`](../project.md) at the repository root. It is the
source of truth: if this page, `AGENTS.md` or any other document disagrees with it, `project.md`
wins. This page summarises it and maps its sections.

## In one paragraph

A Garmi **workspace** is a Go workspace (`go.work`) of **projects**: apps and libraries, each
with a `project.yaml` that declares its tasks. Inside an app, each feature is a **module**
(`modkit.ModuleDef`) that declares what it imports, provides and exports. `garmi g wire` turns the
modules into plain constructor calls, so there is no reflection and no runtime container.
Controllers declare routes with `//go:route` tags on `net/http`. Pages are **`.gox`** files
(`html/template`, type checked at startup), rendered by streaming SSR, with optional TinyGo **WASM islands**. Web apps can also be **MVC**:
controllers render typed `.gox` **views** (`garmi g resource` generates a whole wired feature). Persistence uses **sqlc** by
default, and an explicit **Unit of Work** session is passed to repositories. The **`garmi` CLI**
builds a project graph, runs tasks in dependency order through a content-addressed cache, works
out what a change affects, enforces module boundaries, and keeps AI-agent files and an MCP server
in sync with the workspace.

## Map of `project.md`

| § | Topic | Read it when you… |
|---|---|---|
| [1](../project.md#1-vision-and-positioning) | Vision and positioning | want to know why Garmi exists |
| [2](../project.md#2-architecture-overview) | Architecture overview | need the big picture and the repository layout |
| [3](../project.md#3-the-moduledef-system) | The ModuleDef system | write or change a feature module |
| [4](../project.md#4-dependency-injection-strategy) | Dependency injection | wonder where a dependency comes from |
| [5](../project.md#5-the-gox-format) | `.gox` format | write pages and layouts |
| [6](../project.md#6-ssr-islands-and-wasm-pipeline) | SSR, islands, WASM and MVC views (§6.1) | add interactivity, or controllers that render views |
| [7](../project.md#7-typescript-71-on-the-native-compiler) | TypeScript 7.1 on the native compiler | use `script: ts` pages |
| [8](../project.md#8-persistence-architecture) | Persistence | add repositories and transactions |
| [9](../project.md#9-cli-reference) | CLI reference | look up a command |
| [10](../project.md#10-workspace-model-schemas) | Workspace schemas | edit `garmi.yaml` or `project.yaml` |
| [11](../project.md#11-dependency-graph-and-cache-design) | Graph and cache | debug `affected` or cache misses |
| [12](../project.md#12-ai-integration) | AI integration | configure agents (see also [ai-integration.md](ai-integration.md)) |
| [13](../project.md#13-mobile-strategy) | Mobile | ship pages to iOS and Android |
| [14](../project.md#14-risk-register) | Risk register | assess what is unproven |
| [15](../project.md#15-phased-roadmap) | Roadmap | want to know what comes next |
| [16](../project.md#16-lessons-applied) | Lessons applied | want the reasoning behind the constraints |

## Decisions

Decisions that change the architecture are recorded as ADRs in [`adr/`](adr/). Once accepted,
an ADR's outcome is folded into `project.md`.

[`frontend/`](frontend/README.md) specifies `.gtx`, a proposed replacement for `.gox`. It is not
implemented and has no accepted ADR yet, so `.gox` (§5) remains the frontend.
