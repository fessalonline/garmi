//go:build ignore

// shared/tabs_context.go — the Go view of the tabs context.
package shared

import "github.com/fessalonline/garmi/pkg/gtx"

type TabsContext struct {
	Active *gtx.SignalState[string]
	Select func(id string)
}

var TabsCtx = gtx.CreateContext[TabsContext]("tabs")
