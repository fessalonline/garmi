package gox

import (
	"fmt"
	"regexp"
	"strings"
)

// SegmentKind classifies a piece of a .gox body.
type SegmentKind int

// Segment kinds.
const (
	// SegText is literal HTML.
	SegText SegmentKind = iota
	// SegStmt is a {% statement %} block.
	SegStmt
	// SegExpr is a {{ expression }} block.
	SegExpr
	// SegComment is a {# comment #} block.
	SegComment
	// SegScript is a <script lang="ts">…</script> block (TypeScript mode only).
	SegScript
)

func (k SegmentKind) String() string {
	return [...]string{"text", "stmt", "expr", "comment", "script"}[k]
}

// Segment is one piece of a .gox body with its position in the .gox file.
type Segment struct {
	Kind SegmentKind
	// Raw is the exact source text, including delimiters.
	Raw string
	// Content is the text inside the delimiters (equal to Raw for Text).
	// For SegScript segments it is the TypeScript source between the tags.
	Content string
	// Offset is the byte offset of Raw in the .gox file.
	Offset int
	// Line and Col (1-based, Col in bytes) locate Raw in the .gox file.
	Line, Col int
	// ContentOffset, ContentLine and ContentCol locate Content in the .gox
	// file; the TypeScript diagnostics mapping uses them to map diagnostics back.
	ContentOffset           int
	ContentLine, ContentCol int
}

// Document is a parsed .gox file.
type Document struct {
	// Name is the file name used in error messages, e.g. "pages/index.gox".
	Name        string
	Frontmatter Frontmatter
	// Source is the whole file.
	Source string
	// Body is the part of Source after the frontmatter.
	Body string
	// BodyOffset and BodyLine locate Body in Source.
	BodyOffset int
	BodyLine   int
	// Segments partition Body in order.
	Segments []Segment
}

// ScriptBlocks returns the TypeScript blocks of the document.
func (d *Document) ScriptBlocks() []Segment {
	var out []Segment
	for _, s := range d.Segments {
		if s.Kind == SegScript {
			out = append(out, s)
		}
	}
	return out
}

// TemplateSource returns the body with TypeScript blocks removed. Newlines
// inside removed blocks are kept so that template line numbers still match
// the .gox file.
func (d *Document) TemplateSource() string {
	var b strings.Builder
	for _, s := range d.Segments {
		if s.Kind == SegScript {
			b.WriteString(strings.Repeat("\n", strings.Count(s.Raw, "\n")))
			continue
		}
		b.WriteString(s.Raw)
	}
	return b.String()
}

var (
	tsOpen  = regexp.MustCompile(`^(?i)<script\s+lang\s*=\s*["']?ts["']?\s*>`)
	tsClose = regexp.MustCompile(`(?i)</script\s*>`)
)

type delim struct {
	open, close string
	kind        SegmentKind
}

var delims = []delim{
	{"{%", "%}", SegStmt},
	{"{{", "}}", SegExpr},
	{"{#", "#}", SegComment},
}

// Parse parses a .gox file. name is used in error messages.
func Parse(name string, src []byte) (*Document, error) {
	fm, bodyOffset, bodyLine, keys, err := parseFrontmatter(name, src)
	if err != nil {
		return nil, err
	}
	doc := &Document{
		Name:        name,
		Frontmatter: fm,
		Source:      string(src),
		Body:        string(src[bodyOffset:]),
		BodyOffset:  bodyOffset,
		BodyLine:    bodyLine,
	}
	p := &scanner{doc: doc, src: doc.Source, pos: bodyOffset}
	if err := p.run(); err != nil {
		return nil, err
	}
	// A <script lang="ts"> block implies "script: ts" unless the frontmatter
	// says otherwise.
	for _, s := range doc.Segments {
		if s.Kind != SegScript || doc.Frontmatter.Script == ScriptTS {
			continue
		}
		if keys["script"] {
			return nil, &Error{File: name, Line: s.Line, Col: s.Col,
				Msg: `<script lang="ts"> block conflicts with "script: go" in the frontmatter (remove the script key, or set it to ts)`}
		}
		doc.Frontmatter.Script = ScriptTS
	}
	if doc.Frontmatter.Script == ScriptGo {
		if err := rejectScriggo(doc); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

var (
	callSyntax  = regexp.MustCompile(`^\s*([A-Za-z_][\w.]*)\(`)
	indexSyntax = regexp.MustCompile(`^\s*\.?([A-Za-z_][\w.]*)\[`)
)

// rejectScriggo reports Scriggo syntax in a `script: go` body, which html/template replaced
// (ADR 0009), with the html/template form to use instead.
func rejectScriggo(doc *Document) error {
	for _, s := range doc.Segments {
		var msg string
		switch s.Kind {
		case SegStmt:
			word, _, _ := strings.Cut(strings.TrimSpace(s.Content), " ")
			switch word {
			case "if":
				msg = "{% if … %} is Scriggo syntax; write {{ if … }} (conditions are functions: {{ if eq .a .b }})"
			case "else":
				msg = "{% else %} is Scriggo syntax; write {{ else }} or {{ else if … }}"
			case "for":
				msg = "{% for … %} is Scriggo syntax; write {{ range .items }} … {{ end }}"
			case "end":
				msg = "{% end %} is Scriggo syntax; write {{ end }}"
			default:
				msg = "{% … %} statements are Scriggo syntax; .gox pages use html/template actions ({{ … }}): move the logic to Go"
			}
		case SegComment:
			msg = "{# … #} is Scriggo syntax; write {{/* … */}}"
		case SegExpr:
			if m := callSyntax.FindStringSubmatch(s.Content); m != nil {
				msg = fmt.Sprintf("{{ %s(…) }} is Scriggo syntax; call functions without parentheses: {{ %s arg1 arg2 }}", m[1], m[1])
				if m[1] == ContentVar {
					msg = "{{ Content() }} is Scriggo syntax; write {{ Content }}"
				}
			} else if m := indexSyntax.FindStringSubmatch(s.Content); m != nil {
				msg = fmt.Sprintf("{{ %s[…] }} is Scriggo syntax; write {{ index .%s key }}", m[1], strings.TrimPrefix(m[1], "."))
			}
		}
		if msg != "" {
			return &Error{File: doc.Name, Line: s.Line, Col: s.Col, Msg: msg}
		}
	}
	return nil
}

// MustParse is Parse that panics on error; intended for tests and embedded pages.
func MustParse(name string, src []byte) *Document {
	d, err := Parse(name, src)
	if err != nil {
		panic(err)
	}
	return d
}

type scanner struct {
	doc *Document
	src string
	pos int
}

func (p *scanner) run() error {
	textStart := p.pos
	for p.pos < len(p.src) {
		rest := p.src[p.pos:]
		if rest[0] == '<' {
			if loc := tsOpen.FindStringIndex(rest); loc != nil {
				p.flushText(textStart)
				if err := p.script(loc[1]); err != nil {
					return err
				}
				textStart = p.pos
				continue
			}
		}
		if d, ok := matchDelim(rest); ok {
			p.flushText(textStart)
			if err := p.block(d); err != nil {
				return err
			}
			textStart = p.pos
			continue
		}
		p.pos++
	}
	p.flushText(textStart)
	return nil
}

func matchDelim(s string) (delim, bool) {
	for _, d := range delims {
		if strings.HasPrefix(s, d.open) {
			return d, true
		}
	}
	return delim{}, false
}

func (p *scanner) flushText(start int) {
	if start < p.pos {
		p.add(SegText, start, p.pos, start, p.pos)
	}
}

// block scans a {% %}, {{ }} or {# #} block, skipping string literals so that
// a closing delimiter inside quotes does not end the block.
func (p *scanner) block(d delim) error {
	start := p.pos
	i := start + len(d.open)
	for i < len(p.src) {
		c := p.src[i]
		if d.kind == SegExpr && strings.HasPrefix(p.src[i:], "/*") {
			// A comment, {{/* … */}}: quotes inside it are not strings.
			end := strings.Index(p.src[i+2:], "*/")
			if end < 0 {
				break
			}
			i += 2 + end + 2
			continue
		}
		if d.kind != SegComment && (c == '"' || c == '\'' || c == '`') {
			end := skipString(p.src, i)
			if end < 0 {
				break
			}
			i = end
			continue
		}
		if strings.HasPrefix(p.src[i:], d.close) {
			end := i + len(d.close)
			p.add(d.kind, start, end, start+len(d.open), i)
			p.pos = end
			return nil
		}
		i++
	}
	line, col := p.lineCol(start)
	return &Error{File: p.doc.Name, Line: line, Col: col, Msg: fmt.Sprintf("unterminated %s block: missing %q", d.open, d.close)}
}

func (p *scanner) script(openLen int) error {
	start := p.pos
	contentStart := start + openLen
	loc := tsClose.FindStringIndex(p.src[contentStart:])
	if loc == nil {
		line, col := p.lineCol(start)
		return &Error{File: p.doc.Name, Line: line, Col: col, Msg: `unterminated <script lang="ts"> block: missing </script>`}
	}
	contentEnd := contentStart + loc[0]
	end := contentStart + loc[1]
	p.add(SegScript, start, end, contentStart, contentEnd)
	p.pos = end
	return nil
}

func (p *scanner) add(kind SegmentKind, start, end, cStart, cEnd int) {
	line, col := p.lineCol(start)
	cl, cc := p.lineCol(cStart)
	p.doc.Segments = append(p.doc.Segments, Segment{
		Kind:          kind,
		Raw:           p.src[start:end],
		Content:       p.src[cStart:cEnd],
		Offset:        start,
		Line:          line,
		Col:           col,
		ContentOffset: cStart,
		ContentLine:   cl,
		ContentCol:    cc,
	})
}

// lineCol returns the 1-based line and byte column of offset in the file.
func (p *scanner) lineCol(offset int) (int, int) {
	before := p.src[:offset]
	line := strings.Count(before, "\n") + 1
	col := offset - strings.LastIndexByte(before, '\n')
	return line, col
}

// skipString returns the offset just past the string literal starting at i,
// or -1 if it is unterminated.
func skipString(s string, i int) int {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		switch {
		case s[j] == '\\' && q != '`':
			j++
		case s[j] == q:
			return j + 1
		case s[j] == '\n' && q != '`':
			return -1
		}
	}
	return -1
}
