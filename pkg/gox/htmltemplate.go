package gox

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/template/parse"
)

// HTMLOptions configures the html/template engine.
type HTMLOptions struct {
	// Layouts maps layout names (as used in the `layout` frontmatter field) to parsed layout
	// documents. A layout places the page with {{ Content }}.
	Layouts map[string]*Document
	// Globals declares the names every template may use:
	//
	//   - a variable is a nil pointer to its type, "title": (*string)(nil). A template reads it
	//     as {{ .title }}; its value is supplied per render in Template.Render's vars, and is
	//     the zero value when it is not.
	//   - a constant is any other value that is not a function, "version": "1.2". A template
	//     reads it as {{ .version }}.
	//   - a function is the function value, "upper": strings.ToUpper, called as
	//     {{ upper .title }}.
	//   - a per-render function is a nil pointer to a function type, "island":
	//     (*IslandFunc)(nil). A template calls it like a function; its value is supplied per
	//     render in vars.
	Globals map[string]any
}

// HTML is the .gox engine: pages and layouts are html/template templates, parsed and type
// checked once (at startup) and rendered with contextual escaping.
type HTML struct {
	opts      HTMLOptions
	funcs     template.FuncMap
	perRender map[string]reflect.Type // per-render function name -> function type
	vars      map[string]reflect.Type // variable and constant name -> type
	defaults  map[string]any          // variable and constant name -> value when not supplied
	err       error                   // an invalid declaration, reported by Compile
}

// NewHTML returns the html/template engine.
func NewHTML(opts HTMLOptions) *HTML {
	e := &HTML{
		opts:      opts,
		funcs:     template.FuncMap{},
		perRender: map[string]reflect.Type{},
		vars:      map[string]reflect.Type{},
		defaults:  map[string]any{},
	}
	for _, name := range sortedNames(opts.Globals) {
		v := opts.Globals[name]
		if builtin[name] || name == ContentVar {
			e.err = fmt.Errorf("gox: global %q has the name of a built-in template function", name)
			continue
		}
		if v == nil {
			e.err = fmt.Errorf("gox: global %q is nil; declare a variable as a nil pointer to its type, e.g. (*string)(nil)", name)
			continue
		}
		rv := reflect.ValueOf(v)
		rt := rv.Type()
		switch {
		case rt.Kind() == reflect.Func:
			e.funcs[name] = v
		case rt.Kind() == reflect.Pointer && rv.IsNil() && rt.Elem().Kind() == reflect.Func:
			e.perRender[name] = rt.Elem()
		case rt.Kind() == reflect.Pointer && rv.IsNil():
			e.vars[name] = rt.Elem()
			e.defaults[name] = reflect.Zero(rt.Elem()).Interface()
		default:
			e.vars[name] = rt
			e.defaults[name] = v
		}
	}
	return e
}

// ContentVar is the per-render function a layout calls to place the page: {{ Content }}.
// For a layout compiled with CompileLayout, its value is supplied per render as
// vars[ContentVar], a func() template.HTML.
const ContentVar = "Content"

// contentType is the type of the Content function.
var contentType = reflect.TypeFor[func() template.HTML]()

// builtin lists the functions html/template defines.
var builtin = map[string]bool{
	"and": true, "or": true, "not": true, "len": true, "index": true, "slice": true, "call": true,
	"print": true, "printf": true, "println": true, "html": true, "js": true, "urlquery": true,
	"eq": true, "ne": true, "lt": true, "le": true, "gt": true, "ge": true,
}

func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// source is one parsed document of a template set.
type source struct {
	doc *Document
	// shift is how many columns the line prefix adds to the first line of the body.
	shift int
}

// templateText returns doc's template source, prefixed with an invisible comment that spans
// the frontmatter, so that template line numbers are .gox line numbers.
func templateText(doc *Document) (string, int) {
	body := doc.TemplateSource()
	if doc.BodyLine <= 1 {
		return body, 0
	}
	return "{{/*" + strings.Repeat("\n", doc.BodyLine-1) + "*/}}" + body, len("*/}}")
}

// set is a parsed page (and its layout) before any execution.
type set struct {
	master  *template.Template
	root    string // the template executed first: the layout if there is one, else the page
	page    string // the page template
	layout  bool
	sources map[string]source
}

// Compile implements Engine. It parses doc and its layout, checks every variable, field,
// method, function and template name against the declared types, and checks that the
// templates escape cleanly.
func (e *HTML) Compile(doc *Document) (Template, error) {
	if e.err != nil {
		return nil, e.err
	}
	if doc.Frontmatter.Script == ScriptTS {
		return nil, fmt.Errorf("%s: %w", doc.Name, ErrScriptMismatch)
	}
	s, err := e.parse(doc, nil)
	if err != nil {
		return nil, err
	}
	return e.finish(s)
}

// CompileLayout compiles a layout on its own, for pages that html/template does not render
// (`script: ts` pages and .ts templates). The page is supplied per render as vars[ContentVar].
func (e *HTML) CompileLayout(layout *Document) (Template, error) {
	if e.err != nil {
		return nil, e.err
	}
	if layout.Frontmatter.Script == ScriptTS {
		return nil, fmt.Errorf("%s: %w", layout.Name, ErrScriptMismatch)
	}
	s, err := e.parse(nil, layout)
	if err != nil {
		return nil, err
	}
	return e.finish(s)
}

func (e *HTML) finish(s *set) (Template, error) {
	if err := e.check(s); err != nil {
		return nil, err
	}
	if err := e.escape(s); err != nil {
		return nil, err
	}
	return &htmlTemplate{e: e, s: s}, nil
}

// Check parses doc and its layout without the application's declarations: the syntax, the
// layout and the absence of Scriggo syntax. Types are checked by Compile at startup, when the
// declarations are known; Check is what the ssr-build and typecheck executors run.
func (e *HTML) Check(doc *Document) error {
	if doc.Frontmatter.Script == ScriptTS {
		return nil
	}
	docs := []*Document{doc}
	if name := doc.Frontmatter.Layout; name != "" {
		l, err := e.layoutDoc(doc, name)
		if err != nil {
			return err
		}
		docs = append(docs, l)
	}
	for _, d := range docs {
		text, shift := templateText(d)
		t := parse.New(d.Name)
		t.Mode = parse.SkipFuncCheck | parse.ParseComments
		if _, err := t.Parse(text, "", "", map[string]*parse.Tree{}); err != nil {
			return parseError(err, map[string]source{d.Name: {doc: d, shift: shift}}, nil)
		}
	}
	return nil
}

func (e *HTML) layoutDoc(doc *Document, name string) (*Document, error) {
	l, ok := e.opts.Layouts[name]
	if !ok {
		return nil, &Error{File: doc.Name, Line: 1, Msg: fmt.Sprintf("unknown layout %q", name)}
	}
	if l.Frontmatter.Layout != "" {
		return nil, &Error{File: l.Name, Line: 1, Msg: "nested layouts are not supported: a layout cannot declare a layout"}
	}
	if l.Frontmatter.Script == ScriptTS {
		return nil, fmt.Errorf("%s: %w", l.Name, ErrScriptMismatch)
	}
	return l, nil
}

// parse builds the template set: the layout (if any) first, so that the page can use and
// redefine what the layout defines; then the page. Either may be nil.
func (e *HTML) parse(doc, layout *Document) (*set, error) {
	if doc != nil && layout == nil && doc.Frontmatter.Layout != "" {
		l, err := e.layoutDoc(doc, doc.Frontmatter.Layout)
		if err != nil {
			return nil, err
		}
		layout = l
	}
	s := &set{sources: map[string]source{}, layout: layout != nil}
	funcs := template.FuncMap{}
	for k, v := range e.funcs {
		funcs[k] = v
	}
	for k, t := range e.perRender {
		funcs[k] = reflect.Zero(t).Interface() // replaced per clone; see newClone
	}
	if layout != nil {
		funcs[ContentVar] = reflect.Zero(contentType).Interface()
	}
	var docs []*Document
	if layout != nil {
		docs = append(docs, layout)
	}
	if doc != nil {
		docs = append(docs, doc)
	}
	for _, d := range docs {
		text, shift := templateText(d)
		s.sources[d.Name] = source{doc: d, shift: shift}
		var t *template.Template
		if s.master == nil {
			s.master = template.New(d.Name).Funcs(funcs).Option("missingkey=error")
			s.root = d.Name
			t = s.master
		} else {
			t = s.master.New(d.Name)
		}
		if _, err := t.Parse(text); err != nil {
			return nil, parseError(err, s.sources, e.vars)
		}
	}
	if doc != nil {
		s.page = doc.Name
	}
	return s, nil
}

var parseErrRE = regexp.MustCompile(`^template: (.+?):(\d+):(?:(\d+):)? (.*)$`)

// parseError maps an html/template parse error to the .gox file and line.
func parseError(err error, sources map[string]source, vars map[string]reflect.Type) error {
	m := parseErrRE.FindStringSubmatch(err.Error())
	if m == nil {
		return err
	}
	src, ok := sources[m[1]]
	if !ok {
		return err
	}
	line, _ := strconv.Atoi(m[2])
	msg := m[4]
	if f := undefinedFunc.FindStringSubmatch(msg); f != nil {
		switch name := f[1]; {
		case vars[name] != nil:
			msg = fmt.Sprintf("%s; %q is a variable: write {{ .%s }}", msg, name, name)
		case name == ContentVar:
			msg = msg + "; {{ Content }} is only for layouts"
		}
	}
	return &Error{File: src.doc.Name, Line: line, Msg: msg, Err: err}
}

var undefinedFunc = regexp.MustCompile(`^function "(\w+)" not defined`)

// escape runs html/template's escaper on a clone whose functions are stubs, so that context
// errors (an action inside an unquoted attribute, a branch that ends in a different context)
// are reported at startup and no application code runs.
func (e *HTML) escape(s *set) error {
	c, err := s.master.Clone()
	if err != nil {
		return err
	}
	stubs := template.FuncMap{}
	for _, t := range c.Templates() {
		forEachIdent(t.Tree, func(name string) {
			if f, ok := e.funcs[name]; ok {
				stubs[name] = stub(reflect.TypeOf(f))
			}
		})
	}
	c.Funcs(stubs)
	names := []string{s.root}
	if s.layout && s.page != "" {
		names = append(names, s.page)
	}
	for _, name := range names {
		err := c.ExecuteTemplate(io.Discard, name, nil)
		var he *template.Error
		if errors.As(err, &he) && he.ErrorCode != template.OK {
			return escapeError(he, s)
		}
	}
	return nil
}

// stub returns a function of type t that returns zero values.
func stub(t reflect.Type) any {
	return reflect.MakeFunc(t, func([]reflect.Value) []reflect.Value {
		out := make([]reflect.Value, t.NumOut())
		for i := range out {
			out[i] = reflect.Zero(t.Out(i))
		}
		return out
	}).Interface()
}

func escapeError(he *template.Error, s *set) error {
	src, ok := s.sources[he.Name]
	if !ok {
		return he
	}
	line, col := he.Line, 0
	if he.Node != nil {
		// A failed escape clears the clone's trees; the master has the same source text.
		if t := s.master.Lookup(he.Name); t != nil && t.Tree != nil {
			line, col = nodePos(t.Tree, he.Node)
		}
	}
	msg, _, _ := strings.Cut(he.Description, ": {state")
	return src.at(line, col, msg, he)
}

func (src source) at(line, col int, msg string, err error) *Error {
	if line == src.doc.BodyLine && src.doc.BodyLine > 1 && col > src.shift {
		col -= src.shift
	}
	return &Error{File: src.doc.Name, Line: line, Col: col, Msg: msg, Err: err}
}

// nodePos returns the 1-based line and column of n.
func nodePos(t *parse.Tree, n parse.Node) (int, int) {
	loc, _ := t.ErrorContext(n)
	parts := strings.Split(loc, ":")
	if len(parts) < 3 {
		return 0, 0
	}
	line, _ := strconv.Atoi(parts[len(parts)-2])
	col, _ := strconv.Atoi(parts[len(parts)-1])
	return line, col + 1
}

// forEachIdent calls fn with the name of every function the tree calls.
func forEachIdent(t *parse.Tree, fn func(string)) {
	forEachIdentNode(t, func(n *parse.IdentifierNode) { fn(n.Ident) })
}

// htmlTemplate renders a set. html/template cannot be cloned once it has run, so the set keeps
// an unexecuted master and a pool of clones. Each clone's per-render functions forward to the
// state of the render using it.
type htmlTemplate struct {
	e    *HTML
	s    *set
	mu   sync.Mutex // guards cloning the master
	pool sync.Pool
}

type clone struct {
	t *template.Template
	// fns holds this render's per-render functions; the clone's forwarders call them.
	fns map[string]reflect.Value
}

func (t *htmlTemplate) newClone() (*clone, error) {
	t.mu.Lock()
	ct, err := t.s.master.Clone()
	t.mu.Unlock()
	if err != nil {
		return nil, err
	}
	c := &clone{t: ct, fns: map[string]reflect.Value{}}
	fwd := template.FuncMap{}
	types := map[string]reflect.Type{}
	for k, v := range t.e.perRender {
		types[k] = v
	}
	if t.s.layout {
		types[ContentVar] = contentType
	}
	for name, ft := range types {
		fwd[name] = reflect.MakeFunc(ft, func(args []reflect.Value) []reflect.Value {
			f := c.fns[name]
			if !f.IsValid() || f.IsNil() {
				panic(fmt.Sprintf("%s was not supplied for this render", name))
			}
			if ft.IsVariadic() {
				return f.CallSlice(args)
			}
			return f.Call(args)
		}).Interface()
	}
	ct.Funcs(fwd)
	return c, nil
}

// Render implements Template.
func (t *htmlTemplate) Render(ctx context.Context, w io.Writer, vars map[string]any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c, _ := t.pool.Get().(*clone)
	if c == nil {
		var err error
		if c, err = t.newClone(); err != nil {
			return err
		}
	}
	defer func() {
		clear(c.fns)
		t.pool.Put(c)
	}()
	data := make(map[string]any, len(t.e.defaults)+len(vars))
	for k, v := range t.e.defaults {
		data[k] = v
	}
	for k, v := range vars {
		if ft, ok := t.e.perRender[k]; ok || (k == ContentVar && t.s.page == "") {
			if k == ContentVar {
				ft = contentType
			}
			if v != nil {
				fv := reflect.ValueOf(v)
				if !fv.Type().AssignableTo(ft) {
					if !fv.Type().ConvertibleTo(ft) {
						return fmt.Errorf("gox: rendering %s: %s must be a %s, got %T", t.s.root, k, ft, v)
					}
					fv = fv.Convert(ft)
				}
				c.fns[k] = fv
			}
			continue
		}
		data[k] = v
	}
	if t.s.layout && t.s.page != "" {
		// The page renders into the layout where it calls {{ Content }}. text/template turns a
		// panic in a function into an execution error, so the page's error is not lost.
		page := t.s.page
		c.fns[ContentVar] = reflect.ValueOf(func() template.HTML {
			var b strings.Builder
			if err := c.t.ExecuteTemplate(&b, page, data); err != nil {
				panic(err)
			}
			return template.HTML(b.String())
		})
	}
	if err := c.t.ExecuteTemplate(w, t.s.root, data); err != nil {
		return fmt.Errorf("gox: rendering %s: %w", t.name(), err)
	}
	return nil
}

func (t *htmlTemplate) name() string {
	if t.s.page != "" {
		return t.s.page
	}
	return t.s.root
}
