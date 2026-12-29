# 10 — MCP Server (`gtx mcp`)

> **Status: design proposal** — see [`../README.md`](../README.md).

## Transport

- `stdio` (default — for IDE integration)
- HTTP/SSE (for remote agents and CI)

## Tools

| Tool | Input | Output |
|---|---|---|
| `gtx.scaffold.component` | `{ name: string, language: 'ts' \| 'go' }` | `{ path: string, content: string }` |
| `gtx.scaffold.page` | `{ path: string, layout?: string, language: string }` | `{ files: [...], routesPatch: string }` |
| `gtx.scaffold.route` | `{ path: string, page: string, mode: string }` | `{ routesPatch: string }` |
| `gtx.check` | `{}` | `{ diagnostics: Diagnostic[] }` |
| `gtx.explain` | `{ code: string, file: string, line: number }` | `{ explanation: string, fix?: string }` |
| `gtx.fix` | `{ diagnostic: Diagnostic }` | `{ patch: string }` |
| `gtx.build` | `{ mode: string, app: string }` | `{ artifacts: [...], diagnostics: [...] }` |
| `gtx.list.components` | `{}` | `ComponentManifest[]` |
| `gtx.list.routes` | `{}` | `RouteManifest[]` |
| `gtx.list.tokens` | `{}` | `TokenManifest[]` |
| `gtx.info.component` | `{ name: string }` | `{ inputs, outputs, yields, examples }` |
| `gtx.validate.snippet` | `{ code: string, type: 'template' \| 'script' }` | `{ valid: boolean, diagnostics: [] }` |

## Resources

| URI | Content |
|---|---|
| `gtx://manifest/components` | Full component catalog |
| `gtx://manifest/routes` | Route tree |
| `gtx://manifest/tokens` | Design tokens |
| `gtx://schema/gtx` | JSON Schema for `.gtx` |
| `gtx://docs/golden-rules` | The invariant list |
| `gtx://docs/error-codes` | Full diagnostic catalog |

## Prompts

| Prompt | Purpose |
|---|---|
| `gtx.create-component` | Template for generating a component given name / language / behavior |
| `gtx.debug-diagnostic` | Template for diagnosing a specific error |
| `gtx.migrate.react` | Migrate React patterns → `.gtx` |
| `gtx.migrate.vue` | Migrate Vue patterns → `.gtx` |
| `gtx.migrate.angular` | Migrate Angular patterns → `.gtx` |

## Diagnostic payload schema

```json
{
  "code": "GTX104",
  "severity": "error",
  "message": "Reactive identifier `count` used without `()` in template",
  "file": "components/counter.gtx",
  "span": { "startLine": 12, "startCol": 5, "endLine": 12, "endCol": 12 },
  "rule": "explicit-invocation",
  "fix": {
    "type": "patch",
    "unifiedDiff": "--- a/components/counter.gtx
+++ b/components/counter.gtx
@@ -12,1 +12,1 @@
-{{ count }}
+{{ count() }}
"
  },
  "confidence": 0.99
}
```

## Module structure

| Module | Responsibility |
|---|---|
| `pkg/gtx/mcp` | MCP server (stdio + HTTP) |
| `pkg/gtx/mcp/tools` | Tool implementations |
| `pkg/gtx/mcp/resources` | Resource implementations |
| `pkg/gtx/mcp/prompts` | Prompt implementations |
| `pkg/gtx/manifest` | Manifest generation (component, route, token) |
| `pkg/gtx/diagnostics` | Diagnostic payload schema + patch loop |

The tool outputs follow the schemas in [`../schemas/`](../schemas/): `ComponentManifest` is `manifest.schema.json`, `Diagnostic` is `diagnostic.schema.json`, and `gtx://schema/gtx` serves `gtx.schema.json`.
