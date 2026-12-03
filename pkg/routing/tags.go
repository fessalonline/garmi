package routing

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// TagPrefix is the comment directive that declares a route on a controller method.
const TagPrefix = "//go:route"

// RouteSpec is one `//go:route METHOD /path` declaration found in source.
type RouteSpec struct {
	// Receiver is the controller type name without pointer, e.g. "UserController".
	Receiver string
	// Method is the Go method name, e.g. "Show".
	Method string
	// HTTPMethod is the upper-case HTTP verb, e.g. "GET".
	HTTPMethod string
	// Path is the route path as written, e.g. "/users/:id".
	Path string
	// Params are the path parameter names in order, e.g. ["id"].
	Params []string
	// Pos is the position of the tag comment.
	Pos token.Position
}

// Pattern returns the net/http ServeMux pattern for the route, e.g. "GET /users/{id}".
func (r RouteSpec) Pattern() string { return ToServeMuxPattern(r.HTTPMethod, r.Path) }

// TagError is a problem with a route tag, located at Pos.
type TagError struct {
	Pos token.Position
	Msg string
}

func (e *TagError) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

// ErrInvalidPath is wrapped by ValidatePath errors.
var ErrInvalidPath = errors.New("invalid route path")

var httpMethods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}

// ParseFile parses one Go source file (src may be nil to read filename) and
// returns its route tags. All problems are reported together as a joined
// error of *TagError values.
func ParseFile(fset *token.FileSet, filename string, src any) ([]RouteSpec, error) {
	f, err := parser.ParseFile(fset, filename, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	specs, errs := collect(fset, f)
	errs = append(errs, duplicates(specs)...)
	return specs, errors.Join(errs...)
}

// ParseDir parses every non-test .go file in dir (not recursive) and returns
// the route tags sorted by file position. Duplicate routes across files are
// reported.
func ParseDir(dir string) ([]RouteSpec, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	var specs []RouteSpec
	var errs []error
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		s, e := collect(fset, f)
		specs = append(specs, s...)
		errs = append(errs, e...)
	}
	errs = append(errs, duplicates(specs)...)
	return specs, errors.Join(errs...)
}

func collect(fset *token.FileSet, f *ast.File) ([]RouteSpec, []error) {
	var specs []RouteSpec
	var errs []error
	attached := map[*ast.Comment]bool{}

	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Doc == nil {
			continue
		}
		for _, c := range fn.Doc.List {
			if !isTag(c.Text) {
				continue
			}
			attached[c] = true
			pos := fset.Position(c.Slash)
			if fn.Recv == nil || len(fn.Recv.List) == 0 {
				errs = append(errs, &TagError{pos, fmt.Sprintf("%s on function %s: route tags must be on controller methods", TagPrefix, fn.Name.Name)})
				continue
			}
			spec, err := parseTag(c.Text, pos)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			spec.Receiver = receiverName(fn.Recv.List[0].Type)
			spec.Method = fn.Name.Name
			specs = append(specs, spec)
		}
	}
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if isTag(c.Text) && !attached[c] {
				errs = append(errs, &TagError{fset.Position(c.Slash), TagPrefix + " is not attached to a method declaration"})
			}
		}
	}
	return specs, errs
}

func isTag(text string) bool {
	return text == TagPrefix || strings.HasPrefix(text, TagPrefix+" ") || strings.HasPrefix(text, TagPrefix+"\t")
}

func parseTag(text string, pos token.Position) (RouteSpec, error) {
	fields := strings.Fields(strings.TrimPrefix(text, TagPrefix))
	if len(fields) != 2 {
		return RouteSpec{}, &TagError{pos, fmt.Sprintf("want %q, got %q", TagPrefix+" METHOD /path", text)}
	}
	verb, path := fields[0], fields[1]
	if !slices.Contains(httpMethods, verb) {
		return RouteSpec{}, &TagError{pos, fmt.Sprintf("unknown HTTP method %q (want one of %s)", verb, strings.Join(httpMethods, ", "))}
	}
	params, err := ValidatePath(path)
	if err != nil {
		return RouteSpec{}, &TagError{pos, err.Error()}
	}
	return RouteSpec{HTTPMethod: verb, Path: path, Params: params, Pos: pos}, nil
}

// ValidatePath checks a route path such as "/users/:id/posts/:postID" and
// returns its parameter names.
func ValidatePath(path string) ([]string, error) {
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("%w %q: must start with '/'", ErrInvalidPath, path)
	}
	if path == "/" {
		return nil, nil
	}
	if strings.HasSuffix(path, "/") {
		return nil, fmt.Errorf("%w %q: trailing '/' is not allowed", ErrInvalidPath, path)
	}
	var params []string
	for _, seg := range strings.Split(path[1:], "/") {
		switch {
		case seg == "":
			return nil, fmt.Errorf("%w %q: empty path segment", ErrInvalidPath, path)
		case strings.ContainsAny(seg, "{}*?#"):
			return nil, fmt.Errorf("%w %q: segment %q contains a reserved character; use :name for parameters", ErrInvalidPath, path, seg)
		case strings.HasPrefix(seg, ":"):
			name := seg[1:]
			if !isIdent(name) {
				return nil, fmt.Errorf("%w %q: parameter %q is not a valid identifier", ErrInvalidPath, path, seg)
			}
			if slices.Contains(params, name) {
				return nil, fmt.Errorf("%w %q: parameter %q appears twice", ErrInvalidPath, path, name)
			}
			params = append(params, name)
		case strings.Contains(seg, ":"):
			return nil, fmt.Errorf("%w %q: ':' is only allowed at the start of a segment", ErrInvalidPath, path)
		}
	}
	return params, nil
}

// ToServeMuxPattern converts a method and a ":param" path into a Go 1.22+
// ServeMux pattern: ToServeMuxPattern("GET", "/users/:id") == "GET /users/{id}".
// The root path maps to "/{$}" so that it matches exactly.
func ToServeMuxPattern(method, path string) string {
	if path == "/" {
		return method + " /{$}"
	}
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") {
			segs[i] = "{" + s[1:] + "}"
		}
	}
	return method + " " + strings.Join(segs, "/")
}

func duplicates(specs []RouteSpec) []error {
	var errs []error
	seen := map[string]RouteSpec{}
	for _, s := range specs {
		key := s.HTTPMethod + " " + shape(s.Path)
		if prev, ok := seen[key]; ok {
			errs = append(errs, &TagError{s.Pos, fmt.Sprintf("duplicate route %s %s (%s.%s) conflicts with %s.%s at %s",
				s.HTTPMethod, s.Path, s.Receiver, s.Method, prev.Receiver, prev.Method, prev.Pos)})
			continue
		}
		seen[key] = s
	}
	return errs
}

// shape replaces parameter names with ":" so "/u/:id" and "/u/:name" collide.
func shape(path string) string {
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") {
			segs[i] = ":"
		}
	}
	return strings.Join(segs, "/")
}

func receiverName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return receiverName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return receiverName(t.X)
	case *ast.IndexListExpr:
		return receiverName(t.X)
	}
	return ""
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		isLetter := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		isDigit := r >= '0' && r <= '9'
		if !isLetter && (i == 0 || !isDigit) {
			return false
		}
	}
	return true
}
