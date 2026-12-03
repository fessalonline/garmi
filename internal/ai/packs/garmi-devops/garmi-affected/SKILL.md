---
name: garmi-affected
description: Find which Garmi projects a change affects and run only their tasks (garmi affected --explain, run --affected, graph deps/rdeps). Use in CI or before running broad builds and tests.
---

# Affected projects

- `garmi affected --base main --explain` diffs against the merge base (plus untracked
  files), maps files to projects, and adds transitive dependents with the reason chain.
- `garmi run test --affected --base main` runs only those projects.
- `garmi graph deps <p>` / `garmi graph rdeps <p>` show dependency closures.
- A change to a `globalInputs` file in `garmi.yaml` affects every project.
- Through MCP: `affected_projects` and `workspace_graph`.
- Dependencies must be declared in `project.yaml`; `garmi graph --validate` fails on
  undeclared imports and on cycles.
