package generators

import (
	"regexp"
	"strings"
)

// A small scanner for TypeScript/JavaScript sources, enough to read NestJS
// classes (decorators, constructor parameters, methods, fields) for
// `garmi g migrate`. It is not a TypeScript parser: it tracks brackets,
// strings and comments and reads member signatures.

type tsDecorator struct{ Name, Args string }

type tsParam struct {
	Name       string
	Type       string
	Optional   bool
	Decorators []tsDecorator
}

type tsMember struct {
	Name       string
	Method     bool
	Modifiers  []string
	Decorators []tsDecorator
	Params     []tsParam
	Type       string // return type (method) or field type
	Optional   bool
	Body       string
	Line       int // 1-based line in the file
}

type tsClass struct {
	Name       string
	Decorators []tsDecorator
	Members    []tsMember
	File       string // display path
	Interface  bool
}

func (c *tsClass) decorator(name string) (tsDecorator, bool) {
	for _, d := range c.Decorators {
		if d.Name == name {
			return d, true
		}
	}
	return tsDecorator{}, false
}

func (m *tsMember) has(mod string) bool {
	for _, x := range m.Modifiers {
		if x == mod {
			return true
		}
	}
	return false
}

// skipString returns the index after the string literal starting at i.
func skipString(s string, i int) int {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			j++
		case q:
			return j + 1
		}
	}
	return len(s)
}

// skipComment returns the index after a comment at i, or i.
func skipComment(s string, i int) int {
	if i+1 >= len(s) || s[i] != '/' {
		return i
	}
	switch s[i+1] {
	case '/':
		if e := strings.IndexByte(s[i:], '\n'); e >= 0 {
			return i + e + 1
		}
		return len(s)
	case '*':
		if e := strings.Index(s[i+2:], "*/"); e >= 0 {
			return i + 2 + e + 2
		}
		return len(s)
	}
	return i
}

// matching returns the index of the bracket closing the one at i.
func matching(s string, i int) int {
	open := s[i]
	close := map[byte]byte{'(': ')', '{': '}', '[': ']', '<': '>'}[open]
	depth := 0
	for j := i; j < len(s); j++ {
		if k := skipComment(s, j); k != j {
			j = k - 1
			continue
		}
		switch c := s[j]; {
		case c == '\'' || c == '"' || c == '`':
			j = skipString(s, j) - 1
		case c == open:
			depth++
		case c == close:
			depth--
			if depth == 0 {
				return j
			}
		case open == '<' && (c == '(' || c == '{' || c == ';'):
			return -1 // not a generic bracket
		}
	}
	return -1
}

// splitTop splits s at sep characters outside brackets and strings.
func splitTop(s string, sep byte) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'' || c == '"' || c == '`':
			i = skipString(s, i) - 1
		case c == '(' || c == '{' || c == '[' || c == '<':
			depth++
		case c == ')' || c == '}' || c == ']' || (c == '>' && (i == 0 || s[i-1] != '=')):
			depth--
		case c == sep && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if strings.TrimSpace(s[start:]) != "" {
		out = append(out, s[start:])
	}
	return out
}

var classRE = regexp.MustCompile(`(?m)^[ \t]*export\s+(?:default\s+)?(?:abstract\s+)?(class|interface)\s+(\w+)[^{]*\{`)

// scanClasses returns the exported classes and interfaces of a file.
func scanClasses(src, file string) []*tsClass {
	var out []*tsClass
	for _, m := range classRE.FindAllStringSubmatchIndex(src, -1) {
		open := m[1] - 1
		end := matching(src, open)
		if end < 0 {
			continue
		}
		c := &tsClass{Name: src[m[4]:m[5]], File: file, Interface: src[m[2]:m[3]] == "interface"}
		c.Decorators = precedingDecorators(src, m[0])
		baseLine := 1 + strings.Count(src[:open+1], "\n")
		c.Members = scanMembers(src[open+1:end], baseLine)
		out = append(out, c)
	}
	return out
}

var decoratorRE = regexp.MustCompile(`@(\w+)\s*\(`)

// precedingDecorators reads decorators written right before position i.
func precedingDecorators(src string, i int) []tsDecorator {
	// Walk back over whitespace and decorator calls.
	region := src[:i]
	start := len(region)
	for {
		t := strings.TrimRight(region[:start], " \t\r\n")
		if !strings.HasSuffix(t, ")") {
			break
		}
		// find the '@' whose call ends here
		at := strings.LastIndex(t, "@")
		for at >= 0 {
			if m := decoratorRE.FindStringIndex(t[at:]); m != nil && m[0] == 0 {
				if e := matching(t, at+m[1]-1); e == len(t)-1 {
					break
				}
			}
			at = strings.LastIndex(t[:at], "@")
		}
		if at < 0 {
			break
		}
		start = at
	}
	return parseDecorators(src[start:i])
}

func parseDecorators(s string) []tsDecorator {
	var out []tsDecorator
	for i := 0; i < len(s); {
		m := decoratorRE.FindStringSubmatchIndex(s[i:])
		if m == nil {
			break
		}
		open := i + m[1] - 1
		end := matching(s, open)
		if end < 0 {
			break
		}
		out = append(out, tsDecorator{Name: s[i+m[2] : i+m[3]], Args: strings.TrimSpace(s[open+1 : end])})
		i = end + 1
	}
	return out
}

var modifiers = map[string]bool{"public": true, "private": true, "protected": true, "readonly": true, "static": true,
	"async": true, "abstract": true, "override": true, "declare": true, "get": false, "set": false}

// scanMembers reads the members of a class or interface body.
func scanMembers(body string, baseLine int) []tsMember {
	var out []tsMember
	var decos []tsDecorator
	i := 0
	for i < len(body) {
		if k := skipComment(body, i); k != i {
			i = k
			continue
		}
		c := body[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ';' || c == ',' {
			i++
			continue
		}
		if c == '@' {
			m := decoratorRE.FindStringSubmatchIndex(body[i:])
			if m == nil || m[0] != 0 {
				i++
				continue
			}
			end := matching(body, i+m[1]-1)
			if end < 0 {
				break
			}
			decos = append(decos, tsDecorator{Name: body[i+m[2] : i+m[3]], Args: strings.TrimSpace(body[i+m[1] : end])})
			i = end + 1
			continue
		}
		mem := tsMember{Decorators: decos, Line: baseLine + strings.Count(body[:i], "\n")}
		decos = nil
		// Modifiers and name.
		for {
			j := i
			for j < len(body) && (isIdentByte(body[j]) || body[j] == '$') {
				j++
			}
			if j == i {
				break
			}
			word := body[i:j]
			i = j
			for i < len(body) && (body[i] == ' ' || body[i] == '\t') {
				i++
			}
			if modifiers[word] && i < len(body) && isIdentByte(body[i]) {
				mem.Modifiers = append(mem.Modifiers, word)
				continue
			}
			mem.Name = word
			break
		}
		if mem.Name == "" { // unknown syntax: skip a character
			i++
			continue
		}
		if i < len(body) && body[i] == '?' {
			mem.Optional = true
			i++
		}
		if i < len(body) && body[i] == '<' { // generic method
			if e := matching(body, i); e > 0 {
				i = e + 1
			}
		}
		if i < len(body) && body[i] == '(' {
			end := matching(body, i)
			if end < 0 {
				break
			}
			mem.Method = true
			mem.Params = parseParams(body[i+1 : end])
			i = end + 1
			// Return type up to the body or end of signature.
			j := i
			for j < len(body) && body[j] != '{' && body[j] != ';' && body[j] != '\n' {
				if body[j] == '<' || body[j] == '(' || body[j] == '[' {
					if e := matching(body, j); e > 0 {
						j = e + 1
						continue
					}
				}
				j++
			}
			// A return type may itself be an object literal type: ": { a: string } {"
			mem.Type = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(body[i:j]), ":"))
			i = j
			if i < len(body) && body[i] == '{' {
				end := matching(body, i)
				if end < 0 {
					break
				}
				mem.Body = body[i+1 : end]
				i = end + 1
			}
			out = append(out, mem)
			continue
		}
		// Field: ": type" then optional "= initializer", up to ';' or newline at depth 0.
		j := i
		for j < len(body) && body[j] != ';' && body[j] != '\n' {
			switch body[j] {
			case '(', '{', '[', '<':
				if e := matching(body, j); e > 0 {
					j = e + 1
					continue
				}
			case '\'', '"', '`':
				j = skipString(body, j)
				continue
			}
			j++
		}
		decl := strings.TrimSpace(body[i:j])
		if t, ok := strings.CutPrefix(decl, ":"); ok {
			if k := strings.Index(t, "="); k >= 0 && !strings.HasPrefix(t[k:], "=>") {
				t = t[:k]
			}
			mem.Type = strings.TrimSpace(t)
		}
		i = j
		out = append(out, mem)
	}
	return out
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func parseParams(s string) []tsParam {
	var out []tsParam
	for _, raw := range splitTop(s, ',') {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		p := tsParam{}
		for strings.HasPrefix(raw, "@") {
			ds := parseDecorators(raw)
			if len(ds) == 0 {
				break
			}
			p.Decorators = append(p.Decorators, ds[0])
			m := decoratorRE.FindStringIndex(raw)
			end := matching(raw, m[1]-1)
			raw = strings.TrimSpace(raw[end+1:])
		}
		if k := strings.Index(raw, "="); k >= 0 && !strings.Contains(raw[:k], ":") {
			raw = raw[:k]
		}
		name, typ, _ := strings.Cut(raw, ":")
		fields := strings.Fields(name)
		if len(fields) == 0 {
			continue
		}
		p.Name = fields[len(fields)-1]
		if strings.HasSuffix(p.Name, "?") {
			p.Optional, p.Name = true, strings.TrimSuffix(p.Name, "?")
		}
		if k := strings.Index(typ, "="); k >= 0 {
			typ = typ[:k]
		}
		p.Type = strings.TrimSpace(typ)
		out = append(out, p)
	}
	return out
}

// unquote returns the first string literal in s ("" if none).
func unquote(s string) string {
	s = strings.TrimSpace(s)
	for i := 0; i < len(s); i++ {
		if c := s[i]; c == '\'' || c == '"' || c == '`' {
			e := skipString(s, i)
			return s[i+1 : e-1]
		}
	}
	return ""
}
