---
name: garmi-mvc
description: Serve .gox pages from a Garmi web app with pkg/mvc (Load, Globals, Data, streaming SSR, dev reload). Use when connecting pages to data or changing how a web app renders.
---

# pkg/mvc

```go
views, err := mvc.Load(site.FS(), mvc.Options{
	Globals:    site.Globals,      // variable declarations: "title": (*string)(nil)
	CompiledTS: site.CompiledTS(), // dist/ssr/ts, for `script: ts` pages
	Islands:    site.Islands(),    // dist/wasm, served at /_garmi/islands/
	Reload:     site.Dev(),        // garmi run serve: re-read pages on change
})
views.Register(router, site.Data) // one GET route per page; streamed responses
```

- `Data(r, page)` returns the variables of a request; errors render a 500.
- Pages compile at startup; a template error fails startup with the .gox position.
- `views.Warnings` lists pages that cannot be served (e.g. a TS page without compiled
  JavaScript); log them.
- Controllers (JSON APIs) and pages share one `routing.Router`.
