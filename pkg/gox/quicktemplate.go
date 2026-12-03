package gox

import (
	"fmt"
	"strings"
)

// Quicktemplate transpiles .gox pages to quicktemplate (.qtpl) source. The
// ssr-build executor runs `qtc` on the result to produce compiled Go code.
//
// Each page becomes `{% func <Name>(p <Name>Props) %}`; the <Name>Props type
// is written by the user in the same package, and expressions refer to its
// fields (e.g. {{ p.Title }}).
type Quicktemplate struct{}

// NewQuicktemplate returns the quicktemplate transpiler engine.
func NewQuicktemplate() *Quicktemplate { return &Quicktemplate{} }

// Name implements Engine.
func (*Quicktemplate) Name() EngineName { return EngineQuicktemplate }

// Compile transpiles doc and returns a *CodegenTemplate; rendering it returns
// ErrRequiresCodegen.
func (q *Quicktemplate) Compile(doc *Document) (Template, error) {
	src, err := q.Transpile(doc)
	if err != nil {
		return nil, err
	}
	name := ComponentName(doc.Name)
	return &CodegenTemplate{Engine: EngineQuicktemplate, FileName: strings.ToLower(name[:1]) + name[1:] + ".qtpl", FuncName: name, Source: src}, nil
}

// Transpile returns the .qtpl source for doc.
func (*Quicktemplate) Transpile(doc *Document) ([]byte, error) {
	if err := checkCodegen(doc, EngineQuicktemplate); err != nil {
		return nil, err
	}
	name := ComponentName(doc.Name)
	e := &qtplEmitter{}
	// Text outside {% func %} is a comment in quicktemplate.
	fmt.Fprintf(&e.b, "%s\n\n{%% func %s(p %sProps) %%}", generatedHeader(doc), name, name)
	if err := walk(doc, e); err != nil {
		return nil, err
	}
	e.b.WriteString("{% endfunc %}\n")
	return []byte(e.b.String()), nil
}

type qtplEmitter struct{ b strings.Builder }

func (e *qtplEmitter) text(s string) { e.b.WriteString(s) }
func (e *qtplEmitter) expr(x string) { fmt.Fprintf(&e.b, "{%%v %s %%}", x) }

func (e *qtplEmitter) open(k stmtKind, clause string) error {
	fmt.Fprintf(&e.b, "{%% %s %s %%}", keyword(k), clause)
	return nil
}

func (e *qtplEmitter) branch(k stmtKind, clause string) error {
	switch k {
	case stmtElseIf:
		fmt.Fprintf(&e.b, "{%% elseif %s %%}", clause)
	case stmtElse:
		e.b.WriteString("{% else %}")
	case stmtCase:
		fmt.Fprintf(&e.b, "{%% case %s %%}", clause)
	case stmtDefault:
		e.b.WriteString("{% default %}")
	}
	return nil
}

func (e *qtplEmitter) close(k stmtKind) error {
	fmt.Fprintf(&e.b, "{%% end%s %%}", keyword(k))
	return nil
}

func (e *qtplEmitter) jump(k stmtKind) error {
	fmt.Fprintf(&e.b, "{%% %s %%}", keyword(k))
	return nil
}

func (e *qtplEmitter) code(s string) error {
	fmt.Fprintf(&e.b, "{%% code %s %%}", s)
	return nil
}
