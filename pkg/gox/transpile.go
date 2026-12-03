package gox

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode"
)

// stmtKind classifies a {% statement %} for the code-generating engines.
type stmtKind int

const (
	stmtCode stmtKind = iota
	stmtFor
	stmtIf
	stmtElseIf
	stmtElse
	stmtSwitch
	stmtCase
	stmtDefault
	stmtEnd
	stmtBreak
	stmtContinue
)

var (
	scriggoOnly = []string{"extends", "import", "macro", "show", "raw", "using"}
	forIn       = regexp.MustCompile(`^[A-Za-z_]\w*(\s*,\s*[A-Za-z_]\w*)?\s+in\s`)
)

// classify returns the statement kind and its clause (the text after the keyword).
func classify(content string) (stmtKind, string, error) {
	s := strings.TrimSpace(content)
	word, rest, _ := strings.Cut(s, " ")
	rest = strings.TrimSpace(rest)
	switch word {
	case "for":
		if forIn.MatchString(rest) {
			return 0, "", fmt.Errorf("%w: `for … in …` is Scriggo-only; write `for _, v := range xs`", ErrUnsupported)
		}
		return stmtFor, rest, nil
	case "if":
		return stmtIf, rest, nil
	case "else":
		if r, ok := strings.CutPrefix(rest, "if "); ok {
			return stmtElseIf, strings.TrimSpace(r), nil
		}
		if rest != "" {
			return 0, "", fmt.Errorf("%w: unexpected text after else: %q", ErrUnsupported, rest)
		}
		return stmtElse, "", nil
	case "switch":
		return stmtSwitch, rest, nil
	case "case":
		return stmtCase, rest, nil
	case "default":
		return stmtDefault, "", nil
	case "end":
		return stmtEnd, rest, nil
	case "break":
		return stmtBreak, "", nil
	case "continue":
		return stmtContinue, "", nil
	}
	for _, kw := range scriggoOnly {
		if word == kw {
			return 0, "", fmt.Errorf("%w: `%s` is Scriggo-only; use engine: scriggo", ErrUnsupported, kw)
		}
	}
	return stmtCode, s, nil
}

// emitter receives the classified pieces of a document in order.
type emitter interface {
	text(s string)
	expr(e string)
	open(k stmtKind, clause string) error   // for, if, switch
	branch(k stmtKind, clause string) error // else if, else, case, default
	close(opened stmtKind) error
	jump(k stmtKind) error // break, continue
	code(s string) error
}

// walk drives an emitter over doc's segments, tracking block nesting so
// that a bare {% end %} closes the right construct.
func walk(doc *Document, e emitter) error {
	var stack []stmtKind
	fail := func(s Segment, err error) error {
		return &Error{File: doc.Name, Line: s.Line, Col: s.Col, Msg: err.Error(), Err: err}
	}
	for _, s := range doc.Segments {
		switch s.Kind {
		case SegText:
			e.text(s.Raw)
		case SegComment, SegScript:
			// Comments are dropped; TypeScript blocks never reach code generators
			// (script: ts is rejected before transpiling).
		case SegExpr:
			e.expr(strings.TrimSpace(s.Content))
		case SegStmt:
			k, clause, err := classify(s.Content)
			if err != nil {
				return fail(s, err)
			}
			switch k {
			case stmtFor, stmtIf, stmtSwitch:
				if clause == "" && k != stmtSwitch {
					return fail(s, fmt.Errorf("%w: empty %s clause", ErrUnsupported, keyword(k)))
				}
				stack = append(stack, k)
				err = e.open(k, clause)
			case stmtElseIf, stmtElse:
				if len(stack) == 0 || stack[len(stack)-1] != stmtIf {
					return fail(s, fmt.Errorf("%w: else outside of if", ErrUnsupported))
				}
				err = e.branch(k, clause)
			case stmtCase, stmtDefault:
				if len(stack) == 0 || stack[len(stack)-1] != stmtSwitch {
					return fail(s, fmt.Errorf("%w: %s outside of switch", ErrUnsupported, strings.Fields(s.Content)[0]))
				}
				err = e.branch(k, clause)
			case stmtEnd:
				if len(stack) == 0 {
					return fail(s, fmt.Errorf("%w: end without an open block", ErrUnsupported))
				}
				top := stack[len(stack)-1]
				if clause != "" && clause != keyword(top) {
					return fail(s, fmt.Errorf("%w: `end %s` closes a %s block", ErrUnsupported, clause, keyword(top)))
				}
				stack = stack[:len(stack)-1]
				err = e.close(top)
			case stmtBreak, stmtContinue:
				err = e.jump(k)
			default:
				err = e.code(clause)
			}
			if err != nil {
				return fail(s, err)
			}
		}
	}
	if len(stack) > 0 {
		return &Error{File: doc.Name, Line: doc.BodyLine, Msg: fmt.Sprintf("unclosed %s block at end of file", keyword(stack[len(stack)-1]))}
	}
	return nil
}

func keyword(k stmtKind) string {
	switch k {
	case stmtFor:
		return "for"
	case stmtIf, stmtElseIf, stmtElse:
		return "if"
	case stmtSwitch, stmtCase, stmtDefault:
		return "switch"
	case stmtBreak:
		return "break"
	case stmtContinue:
		return "continue"
	}
	return "statement"
}

// ComponentName derives an exported Go identifier from a .gox file name:
// "pages/user-list.gox" -> "UserList", "index.gox" -> "Index".
func ComponentName(file string) string {
	base := strings.TrimSuffix(path.Base(strings.ReplaceAll(file, "\\", "/")), path.Ext(file))
	var b strings.Builder
	upper := true
	for _, r := range base {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			upper = true
			continue
		}
		if upper {
			r = unicode.ToUpper(r)
			upper = false
		}
		b.WriteRune(r)
	}
	name := b.String()
	if name == "" || unicode.IsDigit(rune(name[0])) {
		name = "Page" + name
	}
	return name
}

func checkCodegen(doc *Document, engine EngineName) error {
	if err := checkEngine(doc, engine); err != nil {
		return err
	}
	if doc.Frontmatter.Layout != "" {
		return &Error{File: doc.Name, Line: 1, Msg: fmt.Sprintf("layout %q: layouts for %s pages are composed by the ssr-build executor; transpile the page and layout separately", doc.Frontmatter.Layout, engine), Err: ErrUnsupported}
	}
	return nil
}

func generatedHeader(doc *Document) string {
	return fmt.Sprintf("Code generated by garmi from %s. DO NOT EDIT.", doc.Name)
}
