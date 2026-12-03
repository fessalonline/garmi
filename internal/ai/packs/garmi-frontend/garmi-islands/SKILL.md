---
name: garmi-islands
description: Design selective hydration for Garmi pages (per-route island code splitting, __INITIAL_STATE__ contract, TinyGo bundles). Use when deciding what should be interactive on a page.
---

# Islands

- Static HTML stays static; only island roots hydrate. Prefer server rendering and add an
  island only for interaction that cannot be a form or link.
- A page ships only the island named in its `wasm` frontmatter (per-route splitting).
- The server serializes island props into `window.__INITIAL_STATE__[id]`; the island must
  accept exactly that JSON. Version the state struct with the island.
- Islands are TinyGo packages under `islands/<name>`; see the garmi-wasm skill for build steps.
