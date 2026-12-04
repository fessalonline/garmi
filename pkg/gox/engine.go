package gox

import (
	"context"
	"errors"
	"io"
)

// Template is a compiled page.
type Template interface {
	// Render writes the page to w. vars supplies values for the variables and per-render
	// functions the engine declared (see HTMLOptions.Globals).
	Render(ctx context.Context, w io.Writer, vars map[string]any) error
}

// Engine compiles parsed .gox documents.
type Engine interface {
	Compile(doc *Document) (Template, error)
}

var (
	// ErrScriptMismatch is returned when a `script: ts` page is given to the html/template
	// engine; TypeScript pages run on the goja runtime (NewGoja).
	ErrScriptMismatch = errors.New("gox: `script: ts` pages run on the goja runtime (gox.NewGoja), not on the html/template engine")
	// ErrTSNotCompiled is returned when a `script: ts` page has no compiled
	// JavaScript, or JavaScript built from a different version of the page.
	ErrTSNotCompiled = errors.New("gox: TypeScript template needs compiled JavaScript: run `garmi run ssr` (it compiles .ts templates and `script: ts` pages into dist/ssr/ts)")
)
