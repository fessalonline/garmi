# Context-driven tabs

A Go component (`tabs.gtx`) provides a typed context during SSR; TypeScript components (`tab-button.gtx`, `tab-panel.gtx`) inject it on the client. The page (`home-page.gtx`) fills the provider's named slots with `<yield-group>`. Compare [`../tabs.gtx`](../tabs.gtx), which shares the same state through named scoped yields instead.

In a project these files live in `components/`, `pages/` and `shared/` ([15-project-structure.md](../../specs/15-project-structure.md)).

`.gtx` is a design proposal, so `pkg/gtx` does not exist yet. `shared/tabs_context.go` carries `//go:build ignore` to keep it out of `go build ./...`; a real project would not have that line.
