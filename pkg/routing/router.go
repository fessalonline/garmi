// Package routing provides Garmi's HTTP router and the //go:route tag parser.
//
// The Router is a thin layer over the Go 1.22+ net/http ServeMux. Routes are
// registered explicitly — either by hand (for latency-sensitive workloads) or
// by the RegisterRoutes function that `garmi` generates from //go:route tags.
// No reflection is used on the request path.
package routing

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler

// Route describes a registered route.
type Route struct {
	Method string
	Path   string
}

type table struct {
	mu     sync.Mutex
	mux    *http.ServeMux
	routes []Route
}

// Router registers handlers on a shared ServeMux. Groups share the parent's
// table and inherit its prefix and middleware.
type Router struct {
	t      *table
	prefix string
	mw     []Middleware
}

// New returns an empty Router.
func New() *Router {
	return &Router{t: &table{mux: http.NewServeMux()}}
}

// Use appends middleware applied to routes registered on this router (and its
// groups) after the call. Middleware runs in the order it was added.
func (r *Router) Use(mw ...Middleware) { r.mw = append(r.mw, mw...) }

// Group returns a sub-router whose routes are prefixed with prefix and wrapped
// with this router's middleware followed by mw.
func (r *Router) Group(prefix string, mw ...Middleware) *Router {
	return &Router{
		t:      r.t,
		prefix: joinPath(r.prefix, prefix),
		mw:     append(slices.Clone(r.mw), mw...),
	}
}

// Handle registers h for method and path ("/users/:id"). It returns an error
// for an unknown method, an invalid path or a conflicting route.
func (r *Router) Handle(method, path string, h http.Handler) (err error) {
	method = strings.ToUpper(method)
	if !slices.Contains(httpMethods, method) {
		return fmt.Errorf("routing: unknown HTTP method %q", method)
	}
	full := joinPath(r.prefix, path)
	if _, err := ValidatePath(full); err != nil {
		return fmt.Errorf("routing: %w", err)
	}
	for i := len(r.mw) - 1; i >= 0; i-- {
		h = r.mw[i](h)
	}
	r.t.mu.Lock()
	defer r.t.mu.Unlock()
	defer func() {
		// ServeMux panics on conflicting patterns; surface that as an error.
		if p := recover(); p != nil {
			err = fmt.Errorf("routing: %s %s: %v", method, full, p)
		}
	}()
	r.t.mux.Handle(ToServeMuxPattern(method, full), h)
	r.t.routes = append(r.t.routes, Route{Method: method, Path: full})
	return nil
}

// Fallback registers h for every request no other route matches (any
// method, any path), behind the router's middleware.
func (r *Router) Fallback(h http.Handler) (err error) {
	for i := len(r.mw) - 1; i >= 0; i-- {
		h = r.mw[i](h)
	}
	r.t.mu.Lock()
	defer r.t.mu.Unlock()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("routing: fallback: %v", p)
		}
	}()
	r.t.mux.Handle(joinPath(r.prefix, "/"), h)
	return nil
}

// HandleFunc is Handle for a handler function.
func (r *Router) HandleFunc(method, path string, h http.HandlerFunc) error {
	return r.Handle(method, path, h)
}

// Routes returns all registered routes in registration order.
func (r *Router) Routes() []Route {
	r.t.mu.Lock()
	defer r.t.mu.Unlock()
	return slices.Clone(r.t.routes)
}

// ServeHTTP dispatches to the matching route.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.t.mux.ServeHTTP(w, req)
}

// Param returns the value of a ":name" path parameter.
func Param(req *http.Request, name string) string { return req.PathValue(name) }

func joinPath(prefix, path string) string {
	prefix = strings.TrimSuffix(prefix, "/")
	switch {
	case prefix == "":
		return path
	case path == "/" || path == "":
		return prefix
	default:
		return prefix + path
	}
}
