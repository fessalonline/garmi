package yaml

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

// dump renders a node tree as "kind tag value @line:col" lines, indented by depth.
func dump(n *Node) string {
	var b strings.Builder
	var walk func(n *Node, depth int)
	walk = func(n *Node, depth int) {
		fmt.Fprintf(&b, "%s%s %s %q @%d:%d\n", strings.Repeat("  ", depth), n.Kind, n.Tag, n.Value, n.Line, n.Column)
		for _, c := range n.Content {
			walk(c, depth+1)
		}
	}
	walk(n, 0)
	return b.String()
}

func TestParse(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"scalars and tags", "a: 1\nb: x\nc: true\nd: ~\ne: 1.5\nf: '1'\n", `mapping !!map "" @1:1
  scalar !!str "a" @1:1
  scalar !!int "1" @1:4
  scalar !!str "b" @2:1
  scalar !!str "x" @2:4
  scalar !!str "c" @3:1
  scalar !!bool "true" @3:4
  scalar !!str "d" @4:1
  scalar !!null "~" @4:4
  scalar !!str "e" @5:1
  scalar !!float "1.5" @5:4
  scalar !!str "f" @6:1
  scalar !!str "1" @6:4
`},
		{"nested block", "# head\n---\ntasks:\n  build:\n    options:\n      main: ./cmd/x # why\n  test: {}\n", `mapping !!map "" @3:1
  scalar !!str "tasks" @3:1
  mapping !!map "" @4:3
    scalar !!str "build" @4:3
    mapping !!map "" @5:5
      scalar !!str "options" @5:5
      mapping !!map "" @6:7
        scalar !!str "main" @6:7
        scalar !!str "./cmd/x" @6:13
    scalar !!str "test" @7:3
    mapping !!map "" @7:9
`},
		{"sequences", "a:\n- x\n- y\nb:\n  - k: 1\n    j: 2\n  -\n  - - z\n", `mapping !!map "" @1:1
  scalar !!str "a" @1:1
  sequence !!seq "" @2:1
    scalar !!str "x" @2:3
    scalar !!str "y" @3:3
  scalar !!str "b" @4:1
  sequence !!seq "" @5:3
    mapping !!map "" @5:5
      scalar !!str "k" @5:5
      scalar !!int "1" @5:8
      scalar !!str "j" @6:5
      scalar !!int "2" @6:8
    scalar !!null "" @7:4
    sequence !!seq "" @8:5
      scalar !!str "z" @8:7
`},
		{"flow across lines", "in: [\"a\", b, # c\n  {k: v, n}, [],]\n", `mapping !!map "" @1:1
  scalar !!str "in" @1:1
  sequence !!seq "" @1:5
    scalar !!str "a" @1:6
    scalar !!str "b" @1:11
    mapping !!map "" @2:3
      scalar !!str "k" @2:4
      scalar !!str "v" @2:7
      scalar !!str "n" @2:10
      scalar !!null "" @2:10
    sequence !!seq "" @2:14
`},
		{"quoted keys and escapes", "\"a b\": 'it''s'\nc: \"\\t\\u00e9\\x41\"\nurl: http://x:80/#y\n", `mapping !!map "" @1:1
  scalar !!str "a b" @1:1
  scalar !!str "it's" @1:8
  scalar !!str "c" @2:1
  scalar !!str "\téA" @2:4
  scalar !!str "url" @3:1
  scalar !!str "http://x:80/#y" @3:6
`},
		{"empty values", "a:\nb:\n  c:\n", `mapping !!map "" @1:1
  scalar !!str "a" @1:1
  scalar !!null "" @1:3
  scalar !!str "b" @2:1
  mapping !!map "" @3:3
    scalar !!str "c" @3:3
    scalar !!null "" @3:5
`},
		{"crlf", "a: 1\r\nb: 2\r\n", `mapping !!map "" @1:1
  scalar !!str "a" @1:1
  scalar !!int "1" @1:4
  scalar !!str "b" @2:1
  scalar !!int "2" @2:4
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := Parse([]byte(tt.src))
			require.NoError(t, err)
			assert.Equal(t, tt.want, dump(n))
		})
	}
}

func TestParseEmpty(t *testing.T) {
	for _, src := range []string{"", "\n\n", "# only a comment\n", "---\n"} {
		n, err := Parse([]byte(src))
		assert.NoError(t, err, src)
		assert.Nil(t, n, src)
	}
}

func TestEndLine(t *testing.T) {
	n, err := Parse([]byte("tasks:\n  a: {}\n  b:\n    x: [1,\n      2]\n# after\nname: n\n"))
	require.NoError(t, err)
	assert.Equal(t, 5, n.Content[1].EndLine)
	assert.Equal(t, 7, n.EndLine)
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"anchor", "a: &x 1\n", "line 1, column 4: anchors (&) are not supported"},
		{"alias", "a: *x\n", "line 1, column 4: aliases (*) are not supported"},
		{"tag", "a: !!str 1\n", "line 1, column 4: tags (!) are not supported"},
		{"literal block", "a: |\n  x\n", "line 1, column 4: block scalars (|) are not supported"},
		{"folded block", "- >\n  x\n", "line 1, column 3: block scalars (>) are not supported"},
		{"multi-line plain", "a: x\n  y\n", "line 2, column 3: unexpected indentation"},
		{"multi-line quoted", "a: \"x\n  y\"\n", "line 1, column 4: unterminated quoted string"},
		{"second document", "a: 1\n---\nb: 2\n", "line 2, column 1: multiple documents are not supported"},
		{"document end", "a: 1\n...\n", "line 2, column 1: multiple documents are not supported"},
		{"directive", "%YAML 1.2\n", "line 1, column 1: directives are not supported"},
		{"complex key", "? a\n: b\n", "line 1, column 1: complex mapping keys (?) are not supported"},
		{"tab indent", "a:\n\tb: 1\n", "line 2, column 1: tabs are not allowed for indentation"},
		{"value then key", "a: 1\n  b: 2\n", "line 2, column 3: unexpected indentation"},
		{"mapping in value", "a: b: c\n", "line 1, column 5: mapping values are not allowed here"},
		{"dedent mismatch", "a:\n    b: 1\n  c: 2\n", "line 3, column 3: unexpected indentation"},
		{"trailing content", "- a\n  - b\n", "line 2, column 3: unexpected indentation"},
		{"scalar then more", "a\nb\n", "line 2, column 1: unexpected content \"b\""},
		{"unclosed flow", "a: [1, 2\nb: 3\n", "line 2, column 1: expected ',' or ']' to continue the [ opened at line 1, column 4"},
		{"flow at end", "a: [1, 2\n", "line 1, column 4: unclosed ["},
		{"flow separator", "a: [1 2]x\n", "line 1, column 9: unexpected \"x\" after the value"},
		{"bad escape", "a: \"\\q\"\n", "line 1, column 5: unknown escape \\q"},
		{"seq after value", "a: 1\n- b\n", "line 2, column 1: a sequence entry cannot follow a mapping value"},
		{"not a key", "a: 1\nb\n", "line 2, column 1: expected a mapping key"},
		{"reserved", "a: @x\n", "line 1, column 4: a plain scalar cannot start with '@'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.src))
			assert.ErrorContains(t, err, tt.want)
			var ye *Error
			assert.ErrorAs(t, err, &ye)
		})
	}
}

type level int

func (l *level) UnmarshalYAML(n *Node) error {
	if n.Value == "auto" {
		*l = 0
		return nil
	}
	v, err := strconv.Atoi(n.Value)
	if err != nil {
		return fmt.Errorf("line %d: bad level %q", n.Line, n.Value)
	}
	*l = level(v)
	return nil
}

type inner struct {
	Addr string `yaml:"addr"`
}

type config struct {
	Name    string            `yaml:"name"`
	Count   int               `yaml:"count"`
	Big     uint8             `yaml:"big"`
	Ratio   float64           `yaml:"ratio"`
	On      bool              `yaml:"on"`
	Cache   *bool             `yaml:"cache"`
	Tags    []string          `yaml:"tags"`
	Opts    map[string]any    `yaml:"opts"`
	Env     map[string]string `yaml:"env"`
	Inner   inner             `yaml:"inner"`
	Ptr     *inner            `yaml:"ptr"`
	Level   level             `yaml:"level"`
	Skipped string            `yaml:"-"`
	Untag   string
}

func TestUnmarshal(t *testing.T) {
	src := `name: app
count: 0x10
big: 255
ratio: 2
on: True
cache: false
tags: [a, "b"]
opts: {n: 1, f: 1.5, b: true, s: x, z: ~, l: [1, two], m: {k: v}}
env:
  A: "1"
inner:
  addr: ":80"
ptr:
  addr: x
level: auto
untag: u
`
	var c config
	require.NoError(t, UnmarshalStrict([]byte(src), &c))
	f := false
	assert.Equal(t, config{
		Name: "app", Count: 16, Big: 255, Ratio: 2, On: true, Cache: &f,
		Tags: []string{"a", "b"},
		Opts: map[string]any{"n": 1, "f": 1.5, "b": true, "s": "x", "z": nil, "l": []any{1, "two"}, "m": map[string]any{"k": "v"}},
		Env:  map[string]string{"A": "1"}, Inner: inner{Addr: ":80"}, Ptr: &inner{Addr: "x"}, Untag: "u",
	}, c)
}

func TestUnmarshalNullsAndEmpty(t *testing.T) {
	c := config{Name: "keep", Tags: []string{"x"}}
	require.NoError(t, Unmarshal([]byte("# nothing\n"), &c))
	assert.Equal(t, "keep", c.Name)
	require.NoError(t, Unmarshal([]byte("name:\ntags: []\n"), &c))
	assert.Equal(t, "", c.Name)
	assert.Equal(t, []string{}, c.Tags)

	var g any
	require.NoError(t, Unmarshal([]byte("[.inf, -.Inf, 9223372036854775807, 18446744073709551615]"), &g))
	l := g.([]any)
	assert.True(t, math.IsInf(l[0].(float64), 1))
	assert.True(t, math.IsInf(l[1].(float64), -1))
	assert.Equal(t, 9223372036854775807, l[2])
	assert.Equal(t, uint64(18446744073709551615), l[3])
}

func TestUnmarshalErrors(t *testing.T) {
	tests := []struct {
		name, src string
		strict    bool
		want      string
	}{
		{"unknown field strict", "name: a\nnope: 1\n", true, `line 2, column 1: unknown field "nope" in yaml.config`},
		{"duplicate key", "name: a\nname: b\n", false, `line 2, column 1: duplicate key "name"`},
		{"duplicate map key", "env:\n  A: 1\n  A: 2\n", false, `line 3, column 3: duplicate key "A"`},
		{"duplicate generic key", "opts: {a: 1, a: 2}\n", false, `line 1, column 14: duplicate key "a"`},
		{"quoted bool", "on: \"true\"\n", false, `line 1, column 5: cannot decode "true" into bool`},
		{"yes is not a bool", "on: yes\n", false, `cannot decode "yes" into bool`},
		{"int overflow", "big: 256\n", false, `line 1, column 6: cannot decode "256" into uint8`},
		{"string into int", "count: x\n", false, `cannot decode "x" into int`},
		{"mapping into string", "name: {a: 1}\n", false, "line 1, column 7: cannot decode a mapping into string"},
		{"scalar into slice", "tags: a\n", false, "line 1, column 7: cannot decode a scalar into []string"},
		{"scalar into struct", "inner: a\n", false, "cannot decode a scalar into yaml.inner"},
		{"unmarshaler error", "level: high\n", false, `line 1: bad level "high"`},
		{"syntax error", "name: [\n", false, "unclosed ["},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var c config
			var err error
			if tt.strict {
				err = UnmarshalStrict([]byte(tt.src), &c)
			} else {
				err = Unmarshal([]byte(tt.src), &c)
			}
			assert.ErrorContains(t, err, tt.want)
		})
	}
	var c config
	assert.NoError(t, Unmarshal([]byte("nope: 1\n"), &c), "unknown fields are ignored unless strict")
	assert.ErrorContains(t, Unmarshal([]byte("a: 1"), c), "non-nil pointer")
}

func TestDecoder(t *testing.T) {
	var c config
	d := NewDecoder(strings.NewReader("nope: 1\n"))
	d.KnownFields(true)
	assert.ErrorContains(t, d.Decode(&c), `unknown field "nope"`)
	assert.ErrorIs(t, NewDecoder(strings.NewReader("")).Decode(&c), io.EOF)

	n, err := Parse([]byte("ssr: false\n"))
	require.NoError(t, err)
	var b bool
	require.NoError(t, n.Content[1].Decode(&b))
	assert.False(t, b)
}

type out struct {
	Version int            `yaml:"version"`
	Name    string         `yaml:"name"`
	List    []string       `yaml:"list"`
	Empty   []string       `yaml:"empty"`
	Omit    string         `yaml:"omit,omitempty"`
	Map     map[string]int `yaml:"map"`
	NoMap   map[string]int `yaml:"noMap"`
	Inner   inner          `yaml:"inner"`
	Ptr     *inner         `yaml:"ptr"`
	Items   []inner        `yaml:"items"`
	Any     any            `yaml:"any"`
	Flag    bool           `yaml:"flag"`
	F       float64        `yaml:"f"`
}

func TestMarshal(t *testing.T) {
	v := out{
		Version: 1, Name: "it's: x", List: []string{"a", "true", "", "#c", "- d", "1.5", "line\nbreak", " pad", "http://x:80"},
		Map: map[string]int{"b": 2, "a": 1}, Inner: inner{Addr: ":80"},
		Items: []inner{{Addr: "x"}, {Addr: "y"}}, Any: []any{1, "s", map[string]any{"k": nil}}, Flag: true, F: 0.5,
	}
	got, err := Marshal(v)
	require.NoError(t, err)
	assert.Equal(t, `version: 1
name: 'it''s: x'
list:
  - a
  - "true"
  - ""
  - '#c'
  - '- d'
  - "1.5"
  - "line\nbreak"
  - ' pad'
  - http://x:80
empty: []
map:
  a: 1
  b: 2
noMap: {}
inner:
  addr: :80
ptr: null
items:
  - addr: x
  - addr: "y"
any:
  - 1
  - s
  - k: null
flag: true
f: 0.5
`, string(got))

	var back out
	require.NoError(t, UnmarshalStrict(got, &back))
	v.Empty, v.NoMap = []string{}, map[string]int{}
	v.Any = []any{1, "s", map[string]any{"k": nil}}
	assert.Equal(t, v, back)
}

func TestMarshalRejects(t *testing.T) {
	_, err := Marshal(map[string]any{"f": func() {}})
	assert.ErrorContains(t, err, "cannot encode")
}

// FuzzParse checks that no input panics, and that what Marshal writes from a decoded document
// parses again.
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"a: 1\n", "- a\n- [b, {c: d}]\n", "k: 'x''y'\n", "k: \"\\u00e9\"\n", "a:\n  b:\n  - c\n",
		"x: [1,\n 2]\n", "? a\n", "a: |\n x\n", "---\na: 1\n...\n", "\t- a\n", "a: b: c\n", "{a: [}\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		n, err := Parse([]byte(src))
		if err != nil || n == nil {
			return
		}
		var g any
		if err := n.Decode(&g); err != nil {
			return
		}
		out, err := Marshal(g)
		if err != nil {
			t.Fatalf("marshal %#v: %v", g, err)
		}
		if _, err := Parse(out); err != nil {
			t.Fatalf("re-parse of %q (from %q): %v", out, src, err)
		}
	})
}
