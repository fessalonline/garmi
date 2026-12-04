// Package yaml reads and writes the subset of YAML that Garmi's files use: block and flow
// mappings and sequences, plain, single-quoted and double-quoted scalars, and comments. Every
// node and every error carries its line and column.
//
// Anchors, aliases, tags, block scalars (| and >), multi-line plain or quoted scalars, complex
// keys and multiple documents are not supported; each is reported with its position.
package yaml

import (
	"fmt"
	"strings"
)

// Kind is the kind of a Node.
type Kind uint8

// Node kinds.
const (
	ScalarNode Kind = iota + 1
	MappingNode
	SequenceNode
)

func (k Kind) String() string {
	switch k {
	case ScalarNode:
		return "scalar"
	case MappingNode:
		return "mapping"
	case SequenceNode:
		return "sequence"
	}
	return "unknown"
}

// Style records how a node was written.
type Style uint8

// Node styles. The zero style is a plain scalar or a block collection.
const (
	FlowStyle Style = 1 << iota
	SingleQuotedStyle
	DoubleQuotedStyle
)

// Resolved tags.
const (
	NullTag  = "!!null"
	BoolTag  = "!!bool"
	IntTag   = "!!int"
	FloatTag = "!!float"
	StrTag   = "!!str"
	MapTag   = "!!map"
	SeqTag   = "!!seq"
)

// Node is a parsed YAML node. A mapping's Content holds keys and values alternately.
type Node struct {
	Kind    Kind
	Style   Style
	Tag     string
	Value   string
	Content []*Node
	// Line and Column are 1-based and point at the node's first character. EndLine is the
	// last line of the node's content.
	Line, Column, EndLine int
}

// Error is a syntax or decoding error at a position.
type Error struct {
	Line, Column int
	Msg          string
}

func (e *Error) Error() string {
	if e.Column > 0 {
		return fmt.Sprintf("line %d, column %d: %s", e.Line, e.Column, e.Msg)
	}
	return fmt.Sprintf("line %d: %s", e.Line, e.Msg)
}

// Parse parses one YAML document. It returns nil for a document without content.
func Parse(src []byte) (*Node, error) {
	p := &parser{src: []byte(strings.ReplaceAll(string(src), "\r\n", "\n")), line: 1, col: 1}
	return p.document()
}

type parser struct {
	src       []byte
	i         int
	line, col int
}

func (p *parser) errf(line, col int, format string, args ...any) error {
	return &Error{Line: line, Column: col, Msg: fmt.Sprintf(format, args...)}
}

func (p *parser) eof() bool { return p.i >= len(p.src) }

func (p *parser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.src[p.i]
}

func (p *parser) peekAt(off int) byte {
	if p.i+off >= len(p.src) {
		return 0
	}
	return p.src[p.i+off]
}

func (p *parser) advance() {
	if p.src[p.i] == '\n' {
		p.line++
		p.col = 1
	} else {
		p.col++
	}
	p.i++
}

func (p *parser) skipSpaces() {
	for !p.eof() && (p.peek() == ' ' || p.peek() == '\t') {
		p.advance()
	}
}

// isBreakOrEnd reports whether b ends a token: end of input, space, tab or newline.
func isBreakOrEnd(b byte) bool { return b == 0 || b == ' ' || b == '\t' || b == '\n' }

// nextLine moves past blank and comment-only lines. The cursor must be at a line start; it
// stays at the start of the next line with content, whose indentation is returned. At the end
// of input it returns -1.
func (p *parser) nextLine() (int, error) {
	for !p.eof() {
		j, ind := p.i, 0
		for j < len(p.src) && p.src[j] == ' ' {
			j++
			ind++
		}
		if j < len(p.src) && p.src[j] == '\t' {
			if k := skipBlank(p.src, j); k < len(p.src) && p.src[k] != '\n' && p.src[k] != '#' {
				return 0, p.errf(p.line, ind+1, "tabs are not allowed for indentation")
			}
		}
		k := skipBlank(p.src, j)
		if k >= len(p.src) || p.src[k] == '\n' || p.src[k] == '#' {
			for !p.eof() && p.peek() != '\n' {
				p.advance()
			}
			if !p.eof() {
				p.advance()
			}
			continue
		}
		return ind, nil
	}
	return -1, nil
}

func skipBlank(b []byte, j int) int {
	for j < len(b) && (b[j] == ' ' || b[j] == '\t') {
		j++
	}
	return j
}

// indent moves from a line start past n spaces.
func (p *parser) indent(n int) {
	for range n {
		p.advance()
	}
}

// endLine accepts trailing spaces and a comment, then moves past the newline.
func (p *parser) endLine() error {
	p.skipSpaces()
	if p.peek() == '#' {
		for !p.eof() && p.peek() != '\n' {
			p.advance()
		}
	}
	if p.eof() {
		return nil
	}
	if p.peek() != '\n' {
		return p.errf(p.line, p.col, "unexpected %q after the value", p.restOfLine())
	}
	p.advance()
	return nil
}

func (p *parser) restOfLine() string {
	j := p.i
	for j < len(p.src) && p.src[j] != '\n' {
		j++
	}
	return strings.TrimSpace(string(p.src[p.i:j]))
}

// lineIs reports whether the line at the cursor (a line start), ignoring a trailing comment,
// is exactly s.
func (p *parser) lineIs(s string) bool {
	rest := p.restOfLine()
	if i := strings.Index(rest, " #"); i >= 0 {
		rest = strings.TrimSpace(rest[:i])
	}
	return rest == s
}

func (p *parser) document() (*Node, error) {
	ind, err := p.nextLine()
	if err != nil || ind < 0 {
		return nil, err
	}
	if ind == 0 && p.peek() == '%' {
		return nil, p.errf(p.line, 1, "directives are not supported")
	}
	if ind == 0 && p.lineIs("---") {
		if err := p.skipLine(); err != nil {
			return nil, err
		}
		if ind, err = p.nextLine(); err != nil || ind < 0 {
			return nil, err
		}
	}
	if ind == 0 && (p.lineIs("---") || p.lineIs("...")) {
		return nil, p.errf(p.line, 1, "multiple documents are not supported")
	}
	p.indent(ind)
	root, err := p.block(ind, true)
	if err != nil {
		return nil, err
	}
	ind, err = p.nextLine()
	if err != nil {
		return nil, err
	}
	if ind >= 0 {
		if ind == 0 && (p.lineIs("---") || p.lineIs("...")) {
			return nil, p.errf(p.line, 1, "multiple documents are not supported")
		}
		return nil, p.errf(p.line, ind+1, "unexpected content %q (check the indentation)", p.restOfLineAt(ind))
	}
	return root, nil
}

func (p *parser) restOfLineAt(ind int) string {
	save := *p
	p.indent(ind)
	s := p.restOfLine()
	*p = save
	return s
}

func (p *parser) skipLine() error {
	for !p.eof() && p.peek() != '\n' {
		p.advance()
	}
	if !p.eof() {
		p.advance()
	}
	return nil
}

// seqEntry reports whether the cursor is at "- " or a "-" that ends the line.
func (p *parser) seqEntry() bool {
	return p.peek() == '-' && isBreakOrEnd(p.peekAt(1))
}

// seqEntryAt looks ahead from a line start for a sequence entry at indentation ind.
func (p *parser) seqEntryAt(ind int) bool {
	j := p.i + ind
	return j < len(p.src) && p.src[j] == '-' && (j+1 >= len(p.src) || isBreakOrEnd(p.src[j+1]))
}

// keyAhead reports whether the current line, from the cursor, starts with a mapping key.
func (p *parser) keyAhead() bool {
	j := p.i
	if j >= len(p.src) {
		return false
	}
	switch c := p.src[j]; c {
	case '"', '\'':
		j++
		for j < len(p.src) && p.src[j] != '\n' {
			if p.src[j] == c {
				if c == '\'' && j+1 < len(p.src) && p.src[j+1] == '\'' {
					j += 2
					continue
				}
				break
			}
			if c == '"' && p.src[j] == '\\' {
				j++
			}
			j++
		}
		if j >= len(p.src) || p.src[j] != c {
			return false
		}
		j = skipBlank(p.src, j+1)
		return j < len(p.src) && p.src[j] == ':' && (j+1 >= len(p.src) || isBreakOrEnd(p.src[j+1]))
	case '[', '{', '#', '&', '*', '!', '|', '>', '%', '@', '`':
		return false
	}
	for ; j < len(p.src) && p.src[j] != '\n'; j++ {
		if p.src[j] == ':' && (j+1 >= len(p.src) || isBreakOrEnd(p.src[j+1])) {
			return true
		}
		if p.src[j] == '#' && j > p.i && (p.src[j-1] == ' ' || p.src[j-1] == '\t') {
			return false
		}
	}
	return false
}

// block parses a block node whose first character is at the cursor, with indentation ind.
// compact allows a mapping or sequence to start mid-line, as in "- key: value".
func (p *parser) block(ind int, compact bool) (*Node, error) {
	switch {
	case p.peek() == '?' && isBreakOrEnd(p.peekAt(1)):
		return nil, p.errf(p.line, p.col, "complex mapping keys (?) are not supported")
	case compact && p.seqEntry():
		return p.sequence(ind)
	case compact && p.keyAhead():
		return p.mapping(ind)
	}
	n, err := p.inline()
	if err != nil {
		return nil, err
	}
	return n, p.endLine()
}

func (p *parser) sequence(ind int) (*Node, error) {
	seq := &Node{Kind: SequenceNode, Tag: SeqTag, Line: p.line, Column: p.col}
	for {
		p.advance() // '-'
		item, err := p.value(ind, false)
		if err != nil {
			return nil, err
		}
		seq.Content = append(seq.Content, item)
		seq.EndLine = item.EndLine
		next, err := p.nextLine()
		if err != nil {
			return nil, err
		}
		if next < ind {
			return seq, nil
		}
		if next > ind {
			return nil, p.errf(p.line, next+1, "unexpected indentation")
		}
		if !p.seqEntryAt(ind) {
			return seq, nil // the parent mapping continues at this indentation
		}
		p.indent(ind)
	}
}

func (p *parser) mapping(ind int) (*Node, error) {
	m := &Node{Kind: MappingNode, Tag: MapTag, Line: p.line, Column: p.col}
	for {
		key, err := p.key()
		if err != nil {
			return nil, err
		}
		p.advance() // ':'
		val, err := p.value(ind, true)
		if err != nil {
			return nil, err
		}
		m.Content = append(m.Content, key, val)
		m.EndLine = val.EndLine
		next, err := p.nextLine()
		if err != nil {
			return nil, err
		}
		if next < ind {
			return m, nil
		}
		if next > ind {
			return nil, p.errf(p.line, next+1, "unexpected indentation")
		}
		if ind == 0 && (p.lineIs("---") || p.lineIs("...")) {
			return m, nil // the document checks for a second document
		}
		p.indent(ind)
		if p.seqEntry() {
			return nil, p.errf(p.line, p.col, "a sequence entry cannot follow a mapping value at the same indentation")
		}
		if !p.keyAhead() {
			if p.peek() == '?' && isBreakOrEnd(p.peekAt(1)) {
				return nil, p.errf(p.line, p.col, "complex mapping keys (?) are not supported")
			}
			return nil, p.errf(p.line, p.col, "expected a mapping key, got %q", p.restOfLine())
		}
	}
}

// key parses a plain or quoted mapping key and leaves the cursor at ':'.
func (p *parser) key() (*Node, error) {
	line, col := p.line, p.col
	var k *Node
	switch p.peek() {
	case '"', '\'':
		var err error
		if k, err = p.quoted(); err != nil {
			return nil, err
		}
		p.skipSpaces()
	default:
		start := p.i
		for !(p.peek() == ':' && isBreakOrEnd(p.peekAt(1))) {
			p.advance()
		}
		k = &Node{Kind: ScalarNode, Value: strings.TrimRight(string(p.src[start:p.i]), " \t")}
		resolve(k)
	}
	k.Line, k.Column, k.EndLine = line, col, line
	return k, nil
}

// value parses what follows "-" or "key:". On the same line it may be a scalar or flow node,
// or, after "-", a compact mapping or sequence; otherwise it is the indented block below.
func (p *parser) value(ind int, inMapping bool) (*Node, error) {
	line, col := p.line, p.col
	p.skipSpaces()
	if !p.eof() && p.peek() != '\n' && p.peek() != '#' {
		return p.block(p.col-1, !inMapping)
	}
	if err := p.endLine(); err != nil {
		return nil, err
	}
	next, err := p.nextLine()
	if err != nil {
		return nil, err
	}
	switch {
	case next > ind:
		p.indent(next)
		return p.block(next, true)
	case next == ind && inMapping && p.seqEntryAt(ind):
		p.indent(ind)
		return p.sequence(ind)
	}
	return &Node{Kind: ScalarNode, Tag: NullTag, Line: line, Column: col, EndLine: line}, nil
}

// inline parses a scalar or flow collection that starts at the cursor in block context.
func (p *parser) inline() (*Node, error) {
	line, col := p.line, p.col
	if err := p.unsupported(); err != nil {
		return nil, err
	}
	switch p.peek() {
	case '[', '{':
		return p.flow()
	case '"', '\'':
		n, err := p.quoted()
		if err != nil {
			return nil, err
		}
		n.Line, n.Column, n.EndLine = line, col, line
		return n, nil
	}
	start := p.i
	for !p.eof() && p.peek() != '\n' {
		if p.peek() == '#' && (p.src[p.i-1] == ' ' || p.src[p.i-1] == '\t') {
			break
		}
		if p.peek() == ':' && isBreakOrEnd(p.peekAt(1)) {
			return nil, p.errf(p.line, p.col, "mapping values are not allowed here")
		}
		p.advance()
	}
	n := &Node{Kind: ScalarNode, Value: strings.TrimRight(string(p.src[start:p.i]), " \t"), Line: line, Column: col, EndLine: line}
	resolve(n)
	return n, nil
}

func (p *parser) unsupported() error {
	switch c := p.peek(); c {
	case '&':
		return p.errf(p.line, p.col, "anchors (&) are not supported")
	case '*':
		return p.errf(p.line, p.col, "aliases (*) are not supported")
	case '!':
		return p.errf(p.line, p.col, "tags (!) are not supported")
	case '|', '>':
		return p.errf(p.line, p.col, "block scalars (%c) are not supported; use a quoted string", c)
	case '%', '@', '`':
		return p.errf(p.line, p.col, "a plain scalar cannot start with %q; quote the value", c)
	}
	return nil
}

// quoted parses a single- or double-quoted scalar on one line.
func (p *parser) quoted() (*Node, error) {
	q := p.peek()
	line, col := p.line, p.col
	p.advance()
	var b strings.Builder
	for {
		if p.eof() || p.peek() == '\n' {
			return nil, p.errf(line, col, "unterminated quoted string (multi-line quoted strings are not supported)")
		}
		c := p.peek()
		switch {
		case c == q && q == '\'' && p.peekAt(1) == '\'':
			b.WriteByte('\'')
			p.advance()
			p.advance()
			continue
		case c == q:
			p.advance()
			style := SingleQuotedStyle
			if q == '"' {
				style = DoubleQuotedStyle
			}
			return &Node{Kind: ScalarNode, Style: style, Tag: StrTag, Value: b.String(), Line: line, Column: col, EndLine: line}, nil
		case c == '\\' && q == '"':
			if err := p.escape(&b); err != nil {
				return nil, err
			}
			continue
		}
		b.WriteByte(c)
		p.advance()
	}
}

func (p *parser) escape(b *strings.Builder) error {
	line, col := p.line, p.col
	p.advance() // '\'
	if p.eof() || p.peek() == '\n' {
		return p.errf(line, col, "multi-line quoted strings are not supported")
	}
	c := p.peek()
	p.advance()
	simple := map[byte]string{
		'0': "\x00", 'a': "\a", 'b': "\b", 't': "\t", '\t': "\t", 'n': "\n", 'v': "\v", 'f': "\f",
		'r': "\r", 'e': "\x1b", ' ': " ", '"': "\"", '/': "/", '\\': "\\",
		'N': "\u0085", '_': " ", 'L': " ", 'P': " ",
	}
	if s, ok := simple[c]; ok {
		b.WriteString(s)
		return nil
	}
	width := map[byte]int{'x': 2, 'u': 4, 'U': 8}[c]
	if width == 0 {
		return p.errf(line, col, "unknown escape \\%c", c)
	}
	if p.i+width > len(p.src) {
		return p.errf(line, col, "short escape \\%c", c)
	}
	var r rune
	for range width {
		d := p.peek()
		var v byte
		switch {
		case d >= '0' && d <= '9':
			v = d - '0'
		case d >= 'a' && d <= 'f':
			v = d - 'a' + 10
		case d >= 'A' && d <= 'F':
			v = d - 'A' + 10
		default:
			return p.errf(line, col, "invalid escape \\%c: %q is not a hex digit", c, d)
		}
		r = r<<4 | rune(v)
		p.advance()
	}
	b.WriteRune(r)
	return nil
}

// skipFlowSpace skips spaces, newlines and comments inside a flow collection.
func (p *parser) skipFlowSpace() {
	for !p.eof() {
		switch c := p.peek(); {
		case c == ' ' || c == '\t' || c == '\n':
			p.advance()
		case c == '#' && (p.i == 0 || isBreakOrEnd(p.src[p.i-1])):
			for !p.eof() && p.peek() != '\n' {
				p.advance()
			}
		default:
			return
		}
	}
}

// flow parses [ ... ] or { ... }, which may span lines.
func (p *parser) flow() (*Node, error) {
	open := p.peek()
	closer := byte(']')
	n := &Node{Kind: SequenceNode, Tag: SeqTag, Style: FlowStyle, Line: p.line, Column: p.col}
	if open == '{' {
		closer = '}'
		n.Kind, n.Tag = MappingNode, MapTag
	}
	line, col := p.line, p.col
	p.advance()
	for {
		p.skipFlowSpace()
		if p.eof() {
			return nil, p.errf(line, col, "unclosed %c", open)
		}
		if p.peek() == closer {
			n.EndLine = p.line
			p.advance()
			return n, nil
		}
		item, err := p.flowItem(closer)
		if err != nil {
			return nil, err
		}
		if open == '{' {
			p.skipFlowSpace()
			var val *Node
			if p.peek() == ':' {
				p.advance()
				p.skipFlowSpace()
				if p.peek() == ',' || p.peek() == closer {
					val = &Node{Kind: ScalarNode, Tag: NullTag, Line: p.line, Column: p.col, EndLine: p.line}
				} else if val, err = p.flowItem(closer); err != nil {
					return nil, err
				}
			} else {
				val = &Node{Kind: ScalarNode, Tag: NullTag, Line: item.Line, Column: item.Column, EndLine: item.Line}
			}
			n.Content = append(n.Content, item, val)
		} else {
			n.Content = append(n.Content, item)
		}
		p.skipFlowSpace()
		switch p.peek() {
		case ',':
			p.advance()
		case closer:
		default:
			if p.eof() {
				return nil, p.errf(line, col, "unclosed %c", open)
			}
			return nil, p.errf(p.line, p.col, "expected ',' or '%c' to continue the %c opened at line %d, column %d; got %q", closer, open, line, col, p.peek())
		}
	}
}

// flowItem parses a scalar or nested collection inside a flow collection.
func (p *parser) flowItem(closer byte) (*Node, error) {
	line, col := p.line, p.col
	if err := p.unsupported(); err != nil {
		return nil, err
	}
	switch p.peek() {
	case '[', '{':
		return p.flow()
	case '"', '\'':
		n, err := p.quoted()
		if err != nil {
			return nil, err
		}
		n.Line, n.Column, n.EndLine = line, col, line
		return n, nil
	case ',', ']', '}':
		return nil, p.errf(line, col, "unexpected %q", p.peek())
	}
	start := p.i
	for !p.eof() {
		c := p.peek()
		if c == '\n' || c == ',' || c == '[' || c == ']' || c == '{' || c == '}' ||
			(c == ':' && (isBreakOrEnd(p.peekAt(1)) || p.peekAt(1) == ',' || p.peekAt(1) == closer)) ||
			(c == '#' && isBreakOrEnd(p.src[p.i-1])) {
			break
		}
		p.advance()
	}
	n := &Node{Kind: ScalarNode, Value: strings.TrimRight(string(p.src[start:p.i]), " \t"), Line: line, Column: col, EndLine: line}
	resolve(n)
	return n, nil
}
