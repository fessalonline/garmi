package gox

import (
	"fmt"
	"html/template"
	"reflect"
	"sort"
	"strconv"
	"text/template/parse"
)

// The checker walks the parse trees of a template set with the declared Go types and reports,
// at startup, what html/template would only report while rendering: unknown variables, fields,
// methods and templates. A value whose type is an interface is not checked further.

// ttype is the type of a value in a template: a Go type, the declared variables (the data of
// the page), or unknown (nil t and not root).
type ttype struct {
	t    reflect.Type
	root bool
}

var (
	unknown  = ttype{}
	boolT    = ttype{t: reflect.TypeFor[bool]()}
	intT     = ttype{t: reflect.TypeFor[int]()}
	stringT  = ttype{t: reflect.TypeFor[string]()}
	float64T = ttype{t: reflect.TypeFor[float64]()}
	errorT   = reflect.TypeFor[error]()
)

type checker struct {
	e      *HTML
	s      *set
	tmpls  map[string]*template.Template
	funcs  map[string]reflect.Type
	errs   []*Error
	seen   map[string]bool // template name + dot type, checked already
	inPage map[string]bool // templates parsed from the page document
}

// scope holds the template variables ($x) visible at a point.
type scope struct {
	parent *scope
	vars   map[string]ttype
}

func (s *scope) lookup(name string) (ttype, bool) {
	for ; s != nil; s = s.parent {
		if t, ok := s.vars[name]; ok {
			return t, true
		}
	}
	return unknown, false
}

func (s *scope) child() *scope { return &scope{parent: s, vars: map[string]ttype{}} }

func (e *HTML) check(s *set) error {
	c := &checker{e: e, s: s, tmpls: map[string]*template.Template{}, funcs: map[string]reflect.Type{}, seen: map[string]bool{}}
	for _, t := range s.master.Templates() {
		c.tmpls[t.Name()] = t
	}
	for k, f := range e.funcs {
		c.funcs[k] = reflect.TypeOf(f)
	}
	for k, t := range e.perRender {
		c.funcs[k] = t
	}
	if s.layout {
		c.funcs[ContentVar] = contentType
	}
	root := ttype{root: true}
	c.template(s.root, root)
	if s.layout && s.page != "" {
		c.template(s.page, root)
		// A page may not call {{ Content }}: only its layout places it.
		c.contentInPage()
	}
	// Templates that nothing calls are still checked, with an unknown dot.
	for _, name := range sortedNames(c.tmpls) {
		if !c.checkedAny(name) {
			c.template(name, unknown)
		}
	}
	if len(c.errs) == 0 {
		return nil
	}
	sort.SliceStable(c.errs, func(i, j int) bool {
		a, b := c.errs[i], c.errs[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	return c.errs[0]
}

func (c *checker) checkedAny(name string) bool {
	for k := range c.seen {
		if len(k) > len(name) && k[:len(name)+1] == name+"\x00" {
			return true
		}
	}
	return false
}

// contentInPage reports {{ Content }} used in the page document.
func (c *checker) contentInPage() {
	src, ok := c.s.sources[c.s.page]
	if !ok {
		return
	}
	for _, t := range c.tmpls {
		if t.Tree == nil || t.Tree.ParseName != c.s.page {
			continue
		}
		tree := t.Tree
		forEachIdentNode(tree, func(n *parse.IdentifierNode) {
			if n.Ident == ContentVar {
				line, col := nodePos(tree, n)
				c.errs = append(c.errs, src.at(line, col, "{{ Content }} is only for layouts; a page is placed by its layout", nil))
			}
		})
	}
}

func (c *checker) fail(tree *parse.Tree, n parse.Node, format string, args ...any) {
	src, ok := c.s.sources[tree.ParseName]
	if !ok {
		return
	}
	line, col := nodePos(tree, n)
	c.errs = append(c.errs, src.at(line, col, fmt.Sprintf(format, args...), nil))
}

// template checks the named template with dot of type dot.
func (c *checker) template(name string, dot ttype) {
	key := name + "\x00" + dot.key()
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	t := c.tmpls[name]
	if t == nil || t.Tree == nil || t.Tree.Root == nil {
		return
	}
	sc := &scope{vars: map[string]ttype{"$": dot}}
	c.list(t.Tree, t.Tree.Root, dot, sc)
}

func (t ttype) key() string {
	switch {
	case t.root:
		return "<root>"
	case t.t == nil:
		return "<unknown>"
	}
	return t.t.String()
}

func (c *checker) list(tree *parse.Tree, l *parse.ListNode, dot ttype, sc *scope) {
	if l == nil {
		return
	}
	for _, n := range l.Nodes {
		c.node(tree, n, dot, sc)
	}
}

func (c *checker) node(tree *parse.Tree, n parse.Node, dot ttype, sc *scope) {
	switch n := n.(type) {
	case *parse.ActionNode:
		c.pipe(tree, n.Pipe, dot, sc)
	case *parse.IfNode:
		inner := sc.child()
		c.pipe(tree, n.Pipe, dot, inner)
		c.list(tree, n.List, dot, inner)
		c.list(tree, n.ElseList, dot, inner)
	case *parse.WithNode:
		inner := sc.child()
		t := c.pipe(tree, n.Pipe, dot, inner)
		c.list(tree, n.List, t, inner)
		c.list(tree, n.ElseList, dot, inner)
	case *parse.RangeNode:
		inner := sc.child()
		t := c.pipe(tree, n.Pipe, dot, sc)
		key, elem := rangeTypes(t)
		switch len(n.Pipe.Decl) {
		case 1:
			inner.vars[n.Pipe.Decl[0].Ident[0]] = elem
		case 2:
			inner.vars[n.Pipe.Decl[0].Ident[0]] = key
			inner.vars[n.Pipe.Decl[1].Ident[0]] = elem
		}
		c.list(tree, n.List, elem, inner)
		c.list(tree, n.ElseList, dot, inner)
	case *parse.TemplateNode:
		arg := unknown
		if n.Pipe != nil {
			arg = c.pipe(tree, n.Pipe, dot, sc)
		}
		if c.tmpls[n.Name] == nil {
			c.fail(tree, n, "template %q is not defined", n.Name)
			return
		}
		c.template(n.Name, arg)
	}
}

// rangeTypes returns the key and element types of ranging over t.
func rangeTypes(t ttype) (ttype, ttype) {
	rt := deref(t.t)
	if rt == nil {
		return unknown, unknown
	}
	switch rt.Kind() {
	case reflect.Slice, reflect.Array:
		return intT, ttype{t: rt.Elem()}
	case reflect.Map:
		return ttype{t: rt.Key()}, ttype{t: rt.Elem()}
	case reflect.Chan:
		return ttype{t: rt.Elem()}, unknown
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return ttype{t: rt}, ttype{t: rt}
	}
	return unknown, unknown
}

func deref(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// pipe checks a pipeline and returns its type. Declared variables are added to sc.
func (c *checker) pipe(tree *parse.Tree, p *parse.PipeNode, dot ttype, sc *scope) ttype {
	if p == nil {
		return unknown
	}
	t := unknown
	for i, cmd := range p.Cmds {
		t = c.command(tree, cmd, dot, sc, i > 0)
	}
	for _, v := range p.Decl {
		if p.IsAssign {
			continue
		}
		sc.vars[v.Ident[0]] = t
	}
	return t
}

func (c *checker) command(tree *parse.Tree, cmd *parse.CommandNode, dot ttype, sc *scope, piped bool) ttype {
	if len(cmd.Args) == 0 {
		return unknown
	}
	for _, a := range cmd.Args[1:] {
		c.operand(tree, a, dot, sc)
	}
	if id, ok := cmd.Args[0].(*parse.IdentifierNode); ok {
		n := len(cmd.Args) - 1
		if piped {
			n++ // the previous command's value is the last argument
		}
		c.arity(tree, id, n)
		return c.call(tree, id, cmd.Args[1:], dot, sc)
	}
	return c.operand(tree, cmd.Args[0], dot, sc)
}

// call returns the result type of a function call.
func (c *checker) call(tree *parse.Tree, id *parse.IdentifierNode, args []parse.Node, dot ttype, sc *scope) ttype {
	switch id.Ident {
	case "not", "eq", "ne", "lt", "le", "gt", "ge":
		return boolT
	case "len":
		return intT
	case "print", "printf", "println", "html", "js", "urlquery":
		return stringT
	case "and", "or":
		return unknown
	case "index":
		if len(args) == 0 {
			return unknown
		}
		t := c.operand(tree, args[0], dot, sc)
		for range args[1:] {
			t = elemType(t)
		}
		return t
	case "slice":
		if len(args) == 0 {
			return unknown
		}
		return c.operand(tree, args[0], dot, sc)
	case "call":
		if len(args) == 0 {
			return unknown
		}
		return result(c.operand(tree, args[0], dot, sc).t)
	}
	if ft, ok := c.funcs[id.Ident]; ok {
		return result(ft)
	}
	return unknown
}

// builtinArity is the number of arguments html/template's functions accept: min and max, with
// max -1 for no limit.
var builtinArity = map[string][2]int{
	"not": {1, 1}, "len": {1, 1}, "ne": {2, 2}, "lt": {2, 2}, "le": {2, 2}, "gt": {2, 2}, "ge": {2, 2},
	"eq": {2, -1}, "and": {1, -1}, "or": {1, -1}, "index": {1, -1}, "slice": {1, 4}, "call": {1, -1},
	"printf": {1, -1}, "print": {0, -1}, "println": {0, -1}, "html": {0, -1}, "js": {0, -1}, "urlquery": {0, -1},
}

// arity reports a call of id with n arguments that the function does not accept.
func (c *checker) arity(tree *parse.Tree, id *parse.IdentifierNode, n int) {
	lim, ok := builtinArity[id.Ident]
	if !ok {
		ft, known := c.funcs[id.Ident]
		if !known || ft.Kind() != reflect.Func {
			return
		}
		lim = [2]int{ft.NumIn(), ft.NumIn()}
		if ft.IsVariadic() {
			lim = [2]int{ft.NumIn() - 1, -1}
		}
	}
	if n < lim[0] || (lim[1] >= 0 && n > lim[1]) {
		want := strconv.Itoa(lim[0])
		switch {
		case lim[1] < 0:
			want = "at least " + want
		case lim[1] != lim[0]:
			want = fmt.Sprintf("%d to %d", lim[0], lim[1])
		}
		c.fail(tree, id, "wrong number of args for %s: want %s got %d", id.Ident, want, n)
	}
}

// elemType is the type of t[i].
func elemType(t ttype) ttype {
	rt := deref(t.t)
	if rt == nil {
		return unknown
	}
	switch rt.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return ttype{t: rt.Elem()}
	case reflect.String:
		return ttype{t: reflect.TypeFor[uint8]()}
	}
	return unknown
}

// result is the type a function of type ft returns to a template.
func result(ft reflect.Type) ttype {
	if ft == nil || ft.Kind() != reflect.Func || ft.NumOut() == 0 {
		return unknown
	}
	if ft.Out(0) == errorT {
		return unknown
	}
	return ttype{t: ft.Out(0)}
}

// operand checks an argument or the head of a command and returns its type.
func (c *checker) operand(tree *parse.Tree, n parse.Node, dot ttype, sc *scope) ttype {
	switch n := n.(type) {
	case *parse.DotNode:
		return dot
	case *parse.FieldNode:
		return c.fields(tree, n, dot, n.Ident, "")
	case *parse.VariableNode:
		t, ok := sc.lookup(n.Ident[0])
		if !ok {
			return unknown // html/template's parser already rejects undefined variables
		}
		return c.fields(tree, n, t, n.Ident[1:], n.Ident[0])
	case *parse.ChainNode:
		t := c.operand(tree, n.Node, dot, sc)
		return c.fields(tree, n, t, n.Field, "")
	case *parse.PipeNode:
		return c.pipe(tree, n, dot, sc.child())
	case *parse.IdentifierNode:
		c.arity(tree, n, 0) // a function used as an argument is called without arguments
		return c.call(tree, n, nil, dot, sc)
	case *parse.StringNode:
		return stringT
	case *parse.BoolNode:
		return boolT
	case *parse.NumberNode:
		switch {
		case n.IsInt:
			return intT
		case n.IsFloat:
			return float64T
		}
		return unknown
	}
	return unknown
}

// fields resolves a chain of field, method and map-key names on t.
func (c *checker) fields(tree *parse.Tree, n parse.Node, t ttype, names []string, base string) ttype {
	path := base
	for _, name := range names {
		prev := path
		path += "." + name
		switch {
		case t.root:
			vt, ok := c.e.vars[name]
			if !ok {
				if _, fn := c.funcs[name]; fn {
					c.fail(tree, n, "%s is a function, not a variable: write {{ %s … }}", path, name)
				} else {
					c.fail(tree, n, "undefined variable %s: declare %q in Globals or in the view's ViewSet", path, name)
				}
				return unknown
			}
			t = ttype{t: vt}
		case t.t == nil:
			return unknown
		default:
			next, ok := member(t.t, name)
			if !ok {
				what := prev
				if what == "" {
					what = "."
				}
				c.fail(tree, n, "%s undefined: %s has no field, method or key %s", path, typeName(t.t, what), name)
				return unknown
			}
			t = next
		}
	}
	return t
}

func typeName(t reflect.Type, expr string) string {
	return fmt.Sprintf("%s (type %s)", expr, t)
}

// member returns the type of t.name: a method, a struct field or a map element.
func member(t reflect.Type, name string) (ttype, bool) {
	if t.Kind() == reflect.Interface {
		if m, ok := t.MethodByName(name); ok {
			return result(m.Type), true
		}
		return unknown, true // the dynamic type decides
	}
	if m, ok := t.MethodByName(name); ok {
		return methodResult(m.Type), true
	}
	if t.Kind() != reflect.Pointer {
		if m, ok := reflect.PointerTo(t).MethodByName(name); ok {
			return methodResult(m.Type), true
		}
	}
	rt := deref(t)
	switch rt.Kind() {
	case reflect.Struct:
		if f, ok := rt.FieldByName(name); ok && f.IsExported() {
			return ttype{t: f.Type}, true
		}
		if m, ok := reflect.PointerTo(rt).MethodByName(name); ok {
			return methodResult(m.Type), true
		}
	case reflect.Map:
		if rt.Key().Kind() == reflect.String {
			return ttype{t: rt.Elem()}, true
		}
	case reflect.Interface:
		return unknown, true
	}
	return unknown, false
}

// methodResult is result for a method type, whose first input is the receiver.
func methodResult(mt reflect.Type) ttype { return result(mt) }

// forEachIdentNode calls fn with every function identifier in the tree.
func forEachIdentNode(t *parse.Tree, fn func(*parse.IdentifierNode)) {
	var walk func(n parse.Node)
	walk = func(n parse.Node) {
		switch n := n.(type) {
		case *parse.ListNode:
			if n == nil {
				return
			}
			for _, c := range n.Nodes {
				walk(c)
			}
		case *parse.ActionNode:
			walk(n.Pipe)
		case *parse.PipeNode:
			if n == nil {
				return
			}
			for _, c := range n.Cmds {
				walk(c)
			}
		case *parse.CommandNode:
			for _, a := range n.Args {
				walk(a)
			}
		case *parse.IdentifierNode:
			fn(n)
		case *parse.ChainNode:
			walk(n.Node)
		case *parse.IfNode:
			walk(n.Pipe)
			walk(n.List)
			walk(n.ElseList)
		case *parse.RangeNode:
			walk(n.Pipe)
			walk(n.List)
			walk(n.ElseList)
		case *parse.WithNode:
			walk(n.Pipe)
			walk(n.List)
			walk(n.ElseList)
		case *parse.TemplateNode:
			walk(n.Pipe)
		}
	}
	if t != nil {
		walk(t.Root)
	}
}
