// Package gox parses and compiles .gox files: YAML frontmatter followed by an
// HTML body interleaved with {% statement %} and {{ expression }} blocks.
//
// Scriggo (the default engine) compiles pages at startup and renders them at
// runtime with contextual autoescaping. quicktemplate and templ are
// compile-time code generators: gox transpiles the body to their source
// format and the ssr-build executor runs the generator.
package gox

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fessalonline/garmi/pkg/yaml"
)

// Script is the scripting language of a page.
type Script string

// Supported scripting languages.
const (
	ScriptGo Script = "go"
	ScriptTS Script = "ts"
)

// EngineName names a template engine.
type EngineName string

// Supported engines.
const (
	EngineScriggo       EngineName = "scriggo"
	EngineQuicktemplate EngineName = "quicktemplate"
	EngineTempl         EngineName = "templ"
)

// Platform is a build target for a page.
type Platform string

// Supported platforms.
const (
	PlatformWeb     Platform = "web"
	PlatformIOS     Platform = "ios"
	PlatformAndroid Platform = "android"
)

// Frontmatter is the validated header of a .gox file.
type Frontmatter struct {
	// Script is "go" (default) or "ts" (opt-in, slower).
	Script Script
	// Engine is "scriggo" (default), "quicktemplate" or "templ".
	Engine EngineName
	// SSR renders the page on the server. Defaults to true.
	SSR bool
	// WASM names the island this page hydrates, if any. Must be an identifier.
	WASM string
	// Layout names the layout the page renders inside. When the key is
	// absent, loaders fill it in with ApplyDefaultLayout.
	Layout string
	// NoLayout is set by "layout: none": the page renders without a layout,
	// and no default is applied.
	NoLayout bool
	// Platforms lists the targets this page ships to. Defaults to [web].
	Platforms []Platform
}

// DefaultFrontmatter returns the frontmatter used when a field (or the whole
// block) is absent.
func DefaultFrontmatter() Frontmatter {
	return Frontmatter{
		Script:    ScriptGo,
		Engine:    EngineScriggo,
		SSR:       true,
		Platforms: []Platform{PlatformWeb},
	}
}

// Error is a problem located in a .gox source file.
type Error struct {
	File string
	Line int
	Col  int
	Msg  string
	Err  error
}

func (e *Error) Error() string {
	file := e.File
	if file == "" {
		file = "<input>"
	}
	if e.Col > 0 {
		return fmt.Sprintf("%s:%d:%d: %s", file, e.Line, e.Col, e.Msg)
	}
	return fmt.Sprintf("%s:%d: %s", file, e.Line, e.Msg)
}

func (e *Error) Unwrap() error { return e.Err }

const fence = "---"

// ParseFrontmatter splits src into frontmatter and body. If src does not start
// with a "---" line, the frontmatter is DefaultFrontmatter and the whole input
// is the body. bodyOffset is the byte offset of the body in src and bodyLine
// its 1-based line number.
func ParseFrontmatter(file string, src []byte) (fm Frontmatter, bodyOffset, bodyLine int, err error) {
	fm, bodyOffset, bodyLine, _, err = parseFrontmatter(file, src)
	return fm, bodyOffset, bodyLine, err
}

// parseFrontmatter is ParseFrontmatter that also returns the keys present.
func parseFrontmatter(file string, src []byte) (fm Frontmatter, bodyOffset, bodyLine int, keys map[string]bool, err error) {
	fm = DefaultFrontmatter()
	keys = map[string]bool{}
	first, rest, _ := cutLine(src)
	if string(trimCR(first)) != fence {
		return fm, 0, 1, keys, nil
	}
	// Find the closing fence.
	offset := len(src) - len(rest)
	line := 2
	yamlStart := offset
	for {
		l, r, more := cutLine(src[offset:])
		if string(trimCR(l)) == fence {
			yamlSrc := src[yamlStart:offset]
			bodyOffset = len(src) - len(r)
			if !more {
				bodyOffset = len(src)
			}
			if err := decodeFrontmatter(file, yamlSrc, &fm, keys); err != nil {
				return fm, 0, 0, keys, err
			}
			return fm, bodyOffset, line + 1, keys, nil
		}
		if !more {
			return fm, 0, 0, keys, &Error{File: file, Line: 1, Col: 1, Msg: "frontmatter opened with --- but never closed"}
		}
		offset = len(src) - len(r)
		line++
	}
}

// decodeFrontmatter parses the YAML block. YAML line numbers are relative to
// the block, which starts on line 2 of the file.
func decodeFrontmatter(file string, src []byte, fm *Frontmatter, keys map[string]bool) error {
	if len(bytes.TrimSpace(src)) == 0 {
		return nil
	}
	root, err := yaml.Parse(src)
	if err != nil {
		e := &Error{File: file, Line: 2, Msg: "invalid frontmatter YAML: " + err.Error(), Err: err}
		var ye *yaml.Error
		if errors.As(err, &ye) {
			e.Line, e.Col, e.Msg = ye.Line+1, ye.Column, "invalid frontmatter YAML: "+ye.Msg
		}
		return e
	}
	if root == nil {
		return nil
	}
	at := func(n *yaml.Node, format string, args ...any) error {
		return &Error{File: file, Line: n.Line + 1, Col: n.Column, Msg: fmt.Sprintf(format, args...)}
	}
	if root.Kind != yaml.MappingNode {
		return at(root, "frontmatter must be a YAML mapping")
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		key := k.Value
		if seen[key] {
			return at(k, "duplicate frontmatter key %q", key)
		}
		seen[key] = true
		keys[key] = true
		switch key {
		case "script":
			s, err := scalar(v)
			if err != nil || !slices.Contains([]Script{ScriptGo, ScriptTS}, Script(s)) {
				return at(v, "script must be one of: go, ts")
			}
			fm.Script = Script(s)
		case "engine":
			s, err := scalar(v)
			if err != nil || !slices.Contains([]EngineName{EngineScriggo, EngineQuicktemplate, EngineTempl}, EngineName(s)) {
				return at(v, "engine must be one of: scriggo, quicktemplate, templ")
			}
			fm.Engine = EngineName(s)
		case "ssr":
			var b bool
			if v.Kind != yaml.ScalarNode || v.Decode(&b) != nil || v.Tag != yaml.BoolTag {
				return at(v, "ssr must be a boolean")
			}
			fm.SSR = b
		case "wasm":
			s, err := scalar(v)
			if err != nil || !isIdent(s) {
				return at(v, "wasm must be an island name (a Go identifier), got %q", v.Value)
			}
			fm.WASM = s
		case "layout":
			s, err := scalar(v)
			if err == nil && s == "none" {
				fm.NoLayout = true
				continue
			}
			if err != nil || !isLayoutName(s) {
				return at(v, "layout must be a name like \"main\" or \"admin/base\", or none; got %q", v.Value)
			}
			fm.Layout = s
		case "platforms":
			if v.Kind != yaml.SequenceNode || len(v.Content) == 0 {
				return at(v, "platforms must be a non-empty list of: web, ios, android")
			}
			var ps []Platform
			for _, item := range v.Content {
				p := Platform(item.Value)
				if item.Kind != yaml.ScalarNode || !slices.Contains([]Platform{PlatformWeb, PlatformIOS, PlatformAndroid}, p) {
					return at(item, "unknown platform %q (want web, ios or android)", item.Value)
				}
				if slices.Contains(ps, p) {
					return at(item, "platform %q listed twice", p)
				}
				ps = append(ps, p)
			}
			fm.Platforms = ps
		default:
			return at(k, "unknown frontmatter key %q (allowed: script, engine, ssr, wasm, layout, platforms)", key)
		}
	}
	return nil
}

func scalar(n *yaml.Node) (string, error) {
	if n.Kind != yaml.ScalarNode {
		return "", fmt.Errorf("not a scalar")
	}
	return n.Value, nil
}

func cutLine(b []byte) (line, rest []byte, more bool) {
	i := bytes.IndexByte(b, '\n')
	if i < 0 {
		return b, nil, false
	}
	return b[:i], b[i+1:], true
}

func trimCR(b []byte) []byte { return bytes.TrimSuffix(b, []byte("\r")) }

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		letter := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		digit := r >= '0' && r <= '9'
		if !letter && (i == 0 || !digit) {
			return false
		}
	}
	return true
}

func isLayoutName(s string) bool {
	if s == "" || strings.HasPrefix(s, "/") || strings.HasSuffix(s, "/") {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
		for _, r := range part {
			if !(r == '_' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
				return false
			}
		}
	}
	return true
}

// IsIdentifier reports whether s is a valid island name (a Go identifier).
func IsIdentifier(s string) bool { return isIdent(s) }
