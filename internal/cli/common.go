package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/fessalonline/garmi/internal/cli/command"
	"github.com/fessalonline/garmi/internal/workspace"
)

// globals are persistent flags shared by every command.
type globals struct {
	dir string
}

// load finds and loads the workspace containing g.dir.
func (g *globals) load() (*workspace.Workspace, error) {
	root, err := workspace.Find(g.dir)
	if err != nil {
		return nil, err
	}
	return workspace.Load(root)
}

// loadGraph loads the workspace and its declared dependency graph.
func (g *globals) loadGraph() (*workspace.Workspace, *workspace.Graph, error) {
	ws, err := g.load()
	if err != nil {
		return nil, nil, err
	}
	gr, err := workspace.NewGraph(ws)
	if err != nil {
		return nil, nil, err
	}
	return ws, gr, nil
}

func (g *globals) cacheDir(ws *workspace.Workspace) string {
	d := ws.Config.Cache.Dir
	if !filepath.IsAbs(d) {
		d = filepath.Join(ws.Root, d)
	}
	return d
}

func out(cmd *command.Command) io.Writer { return cmd.OutOrStdout() }

// exitError carries a non-zero exit without extra printing.
type exitError struct {
	msg string
}

func (e *exitError) Error() string { return e.msg }

func failf(format string, a ...any) error { return &exitError{msg: fmt.Sprintf(format, a...)} }

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
