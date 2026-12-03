---
name: garmi-cache
description: Use and debug the Garmi task cache (content-addressed keys, cache stats/clean/verify, declaring inputs, outputs and env). Use when tasks re-run unexpectedly or return stale results.
---

# Task cache

- Keys hash input files, declared `env`, the command and toolchain, `globalInputs`,
  upstream task keys and dependency sources. Undeclared inputs make tasks non-hermetic.
- `garmi cache stats` shows entries and hit rate; `garmi cache clean` empties it.
- `garmi cache verify` re-runs cached tasks with the cache bypassed and compares outputs;
  a DEFECT means an undeclared input or non-deterministic output: add it to `inputs` or
  `env` in `project.yaml`, or fix the non-determinism.
- `garmi run <task> --skip-cache` forces execution.
- Through MCP: `cache_status`.
