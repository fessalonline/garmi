// Package mcp is the Garmi MCP server (`garmi ai mcp`), built on the
// official Go SDK. It exposes the workspace graph, affected analysis, the
// task runner (declared tasks only), cache status, generators and the
// TypeScript compiler to AI agents, over stdio (default) or HTTP.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/fessalonline/garmi/pkg/tsmap"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Version is reported to clients; set by the CLI.
var Version = "dev"

const instructions = `Garmi workspace tools. Use workspace_graph to see projects and dependencies, ` +
	`affected_projects before running broad tasks, task_runner to run tasks declared in a project's project.yaml ` +
	`(other tasks are rejected), cache_status to explain cache hits and misses, generator_invoke (dryRun first) ` +
	`instead of hand-writing boilerplate, and typecheck_gox / resolve_types for TypeScript in .gox pages.`

// Server serves one workspace.
type Server struct {
	// Root is the workspace root.
	Root string
	// Log receives task and diagnostic output that must not go to stdout
	// (stdout is the MCP transport in stdio mode).
	Log io.Writer

	mu   sync.Mutex
	lsps map[string]*lspSession // project dir -> language server
}

// lspSession is a running TypeScript language server and the tsconfig it
// was started with; a different tsconfig (files added or removed) restarts it.
type lspSession struct {
	lsp    *tsmap.LSP
	config string
}

// New returns a server for the workspace at root.
func New(root string) *Server {
	return &Server{Root: root, Log: io.Discard}
}

// MCP builds the SDK server with every tool registered.
func (s *Server) MCP() *sdk.Server {
	srv := sdk.NewServer(&sdk.Implementation{Name: "garmi", Title: "Garmi workspace", Version: Version},
		&sdk.ServerOptions{Instructions: instructions})
	s.register(srv)
	return srv
}

// Close stops the TypeScript language servers that resolve_types started.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for dir, l := range s.lsps {
		_ = l.lsp.Close()
		delete(s.lsps, dir)
	}
}

// ServeStdio serves over stdin/stdout until the client disconnects.
func (s *Server) ServeStdio(ctx context.Context) error {
	defer s.Close()
	return s.MCP().Run(ctx, &sdk.StdioTransport{})
}

// ServeHTTP serves the streamable HTTP transport at http://addr/mcp until
// ctx is done. ready, if non-nil, receives the bound address.
func (s *Server) ServeHTTP(ctx context.Context, addr string, ready chan<- string) error {
	defer s.Close()
	srv := s.MCP()
	mux := http.NewServeMux()
	mux.Handle("/mcp", sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if ready != nil {
		ready <- ln.Addr().String()
	}
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdown)
	}()
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("mcp http: %w", err)
	}
	return nil
}
