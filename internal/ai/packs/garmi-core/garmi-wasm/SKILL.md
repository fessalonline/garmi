---
name: garmi-wasm
description: Build interactive WASM islands for Garmi pages with TinyGo (frontmatter wasm field, islands/<name>, initial state contract). Use when a page needs client-side interactivity.
---

# WASM islands

Islands are Go packages compiled with TinyGo and hydrated selectively.

1. Scaffold: `garmi g wasm-component <name> -p <web-app>` creates `islands/<name>/main.go`.
2. Reference it from a page: frontmatter `wasm: <name>`, and render the island root with
   `{{ island "<name>" .state }}` where `state` is a declared, JSON-serializable variable.
3. The server writes the state into `window.__INITIAL_STATE__[<id>]`; the island reads
   exactly that JSON. Keep the state struct identical on both sides.
4. Build: `garmi run wasm` (TinyGo) writes `dist/wasm/<name>.wasm` plus `wasm_exec.js`.
   `garmi run serve` rebuilds islands on change.

TinyGo is required. If it is missing the build fails with `ErrTinyGoNotAvailable` and the
install link; do not replace it with standard Go output.
