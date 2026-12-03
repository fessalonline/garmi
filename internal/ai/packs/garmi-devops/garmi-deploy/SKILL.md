---
name: garmi-deploy
description: Build and ship Garmi apps (garmi run build with -trimpath, ldflags, SSR artifacts in dist/ssr, environment configuration, release checks). Use when preparing a release or deployment.
---

# Deploy

1. `garmi doctor`, then `garmi lint boundaries && garmi graph --validate`.
2. `garmi run test` and `garmi cache verify` on a clean checkout.
3. `garmi run ssr` for web apps, then `garmi run build` (binaries in `<app>/dist/`,
   built with `-trimpath`; set `ldflags` in `project.yaml`, e.g. a version `-X`).
4. Ship the binary with `dist/ssr` (compiled TS pages) and `dist/wasm` (islands).
   Pages and layouts are embedded in the binary.
5. Configure by environment: `ADDR`, `DATABASE_URL`, `GARMI_LOG_LEVEL`.
