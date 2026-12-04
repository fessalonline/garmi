package yaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

var (
	intRE   = regexp.MustCompile(`^[-+]?[0-9]+$|^0o[0-7]+$|^0x[0-9a-fA-F]+$`)
	floatRE = regexp.MustCompile(`^[-+]?(\.[0-9]+|[0-9]+(\.[0-9]*)?)([eE][-+]?[0-9]+)?$|^[-+]?\.(inf|Inf|INF)$|^\.(nan|NaN|NAN)$`)
)

// resolve sets the tag of a plain scalar by the YAML 1.2 core schema.
func resolve(n *Node) {
	switch v := n.Value; {
	case v == "" || v == "~" || v == "null" || v == "Null" || v == "NULL":
		n.Tag = NullTag
	case v == "true" || v == "True" || v == "TRUE" || v == "false" || v == "False" || v == "FALSE":
		n.Tag = BoolTag
	case intRE.MatchString(v):
		n.Tag = IntTag
	case floatRE.MatchString(v):
		n.Tag = FloatTag
	default:
		n.Tag = StrTag
	}
}

// Unmarshaler is implemented by types that decode themselves from a node.
type Unmarshaler interface {
	UnmarshalYAML(n *Node) error
}

// Unmarshal decodes a document into v, a non-nil pointer. Unknown mapping keys are ignored.
// An empty document leaves v unchanged.
func Unmarshal(src []byte, v any) error { return unmarshal(src, v, false) }

// UnmarshalStrict is Unmarshal, except that a mapping key with no matching struct field is an
// error.
func UnmarshalStrict(src []byte, v any) error { return unmarshal(src, v, true) }

// Decoder reads one document from a reader.
type Decoder struct {
	r      io.Reader
	strict bool
}

// NewDecoder returns a decoder that reads from r.
func NewDecoder(r io.Reader) *Decoder { return &Decoder{r: r} }

// KnownFields makes unknown mapping keys an error when enabled.
func (d *Decoder) KnownFields(enable bool) { d.strict = enable }

// Decode reads the whole input and decodes it into v. It returns io.EOF for an empty document.
func (d *Decoder) Decode(v any) error {
	src, err := io.ReadAll(d.r)
	if err != nil {
		return err
	}
	n, err := Parse(src)
	if err != nil {
		return err
	}
	if n == nil {
		return io.EOF
	}
	return decodeInto(n, v, d.strict)
}

func unmarshal(src []byte, v any, strict bool) error {
	n, err := Parse(bytes.Clone(src))
	if err != nil || n == nil {
		return err
	}
	return decodeInto(n, v, strict)
}

// Decode decodes the node into v, a non-nil pointer. Unknown mapping keys are ignored.
func (n *Node) Decode(v any) error { return decodeInto(n, v, false) }

func decodeInto(n *Node, v any, strict bool) error {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("yaml: decode needs a non-nil pointer")
	}
	return (&decoder{strict: strict}).decode(n, rv.Elem())
}

type decoder struct{ strict bool }

var unmarshalerType = reflect.TypeFor[Unmarshaler]()

func (d *decoder) fail(n *Node, format string, args ...any) error {
	return &Error{Line: n.Line, Column: n.Column, Msg: fmt.Sprintf(format, args...)}
}

func (d *decoder) decode(n *Node, v reflect.Value) error {
	if v.CanAddr() && v.Addr().Type().Implements(unmarshalerType) {
		if v.Kind() == reflect.Pointer && v.IsNil() && n.Tag != NullTag {
			v.Set(reflect.New(v.Type().Elem()))
		}
		return v.Addr().Interface().(Unmarshaler).UnmarshalYAML(n)
	}
	if n.Tag == NullTag {
		v.SetZero()
		return nil
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		return d.decode(n, v.Elem())
	case reflect.Interface:
		if v.NumMethod() > 0 {
			return d.fail(n, "cannot decode into %s", v.Type())
		}
		g, err := d.generic(n)
		if err != nil {
			return err
		}
		if g == nil {
			v.SetZero()
		} else {
			v.Set(reflect.ValueOf(g))
		}
		return nil
	case reflect.Struct:
		return d.structure(n, v)
	case reflect.Map:
		return d.mapping(n, v)
	case reflect.Slice:
		return d.slice(n, v)
	}
	if n.Kind != ScalarNode {
		return d.fail(n, "cannot decode a %s into %s", n.Kind, v.Type())
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(n.Value)
	case reflect.Bool:
		if n.Tag != BoolTag {
			return d.fail(n, "cannot decode %q into %s", n.Value, v.Type())
		}
		v.SetBool(strings.EqualFold(n.Value, "true"))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i, err := strconv.ParseInt(n.Value, 0, v.Type().Bits())
		if n.Tag != IntTag || err != nil {
			return d.fail(n, "cannot decode %q into %s", n.Value, v.Type())
		}
		v.SetInt(i)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u, err := strconv.ParseUint(n.Value, 0, v.Type().Bits())
		if n.Tag != IntTag || err != nil {
			return d.fail(n, "cannot decode %q into %s", n.Value, v.Type())
		}
		v.SetUint(u)
	case reflect.Float32, reflect.Float64:
		f, err := parseFloat(n)
		if err != nil {
			return d.fail(n, "cannot decode %q into %s", n.Value, v.Type())
		}
		v.SetFloat(f)
	default:
		return d.fail(n, "cannot decode into %s", v.Type())
	}
	return nil
}

func parseFloat(n *Node) (float64, error) {
	switch n.Tag {
	case IntTag:
		i, err := strconv.ParseInt(n.Value, 0, 64)
		return float64(i), err
	case FloatTag:
		s := strings.ToLower(n.Value)
		switch strings.TrimLeft(s, "+-") {
		case ".inf":
			if strings.HasPrefix(s, "-") {
				return math.Inf(-1), nil
			}
			return math.Inf(1), nil
		case ".nan":
			return math.NaN(), nil
		}
		return strconv.ParseFloat(n.Value, 64)
	}
	return 0, fmt.Errorf("not a number")
}

// generic decodes into the types yaml.v3 uses for interface{} values.
func (d *decoder) generic(n *Node) (any, error) {
	switch n.Kind {
	case MappingNode:
		m := map[string]any{}
		for i := 0; i < len(n.Content); i += 2 {
			k, val := n.Content[i], n.Content[i+1]
			if k.Kind != ScalarNode {
				return nil, d.fail(k, "mapping keys must be scalars")
			}
			if _, dup := m[k.Value]; dup {
				return nil, d.fail(k, "duplicate key %q", k.Value)
			}
			g, err := d.generic(val)
			if err != nil {
				return nil, err
			}
			m[k.Value] = g
		}
		return m, nil
	case SequenceNode:
		s := make([]any, 0, len(n.Content))
		for _, item := range n.Content {
			g, err := d.generic(item)
			if err != nil {
				return nil, err
			}
			s = append(s, g)
		}
		return s, nil
	}
	switch n.Tag {
	case NullTag:
		return nil, nil
	case BoolTag:
		return strings.EqualFold(n.Value, "true"), nil
	case IntTag:
		if i, err := strconv.ParseInt(n.Value, 0, 64); err == nil {
			if int64(int(i)) == i {
				return int(i), nil
			}
			return i, nil
		}
		if u, err := strconv.ParseUint(n.Value, 0, 64); err == nil {
			return u, nil
		}
		return n.Value, nil
	case FloatTag:
		return parseFloat(n)
	}
	return n.Value, nil
}

func (d *decoder) slice(n *Node, v reflect.Value) error {
	if n.Kind != SequenceNode {
		return d.fail(n, "cannot decode a %s into %s", n.Kind, v.Type())
	}
	s := reflect.MakeSlice(v.Type(), len(n.Content), len(n.Content))
	for i, item := range n.Content {
		if err := d.decode(item, s.Index(i)); err != nil {
			return err
		}
	}
	v.Set(s)
	return nil
}

func (d *decoder) mapping(n *Node, v reflect.Value) error {
	if n.Kind != MappingNode {
		return d.fail(n, "cannot decode a %s into %s", n.Kind, v.Type())
	}
	if v.IsNil() {
		v.Set(reflect.MakeMapWithSize(v.Type(), len(n.Content)/2))
	}
	seen := map[string]bool{}
	for i := 0; i < len(n.Content); i += 2 {
		k, val := n.Content[i], n.Content[i+1]
		if seen[k.Value] {
			return d.fail(k, "duplicate key %q", k.Value)
		}
		seen[k.Value] = true
		kv := reflect.New(v.Type().Key()).Elem()
		if err := d.decode(k, kv); err != nil {
			return err
		}
		ev := reflect.New(v.Type().Elem()).Elem()
		if err := d.decode(val, ev); err != nil {
			return err
		}
		v.SetMapIndex(kv, ev)
	}
	return nil
}

type field struct {
	name      string
	index     int
	omitEmpty bool
}

// fields lists a struct's YAML fields: the tag name, or the lowercased field name.
func fields(t reflect.Type) []field {
	var out []field
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		out = append(out, field{name: name, index: i, omitEmpty: strings.Contains(","+opts+",", ",omitempty,")})
	}
	return out
}

func (d *decoder) structure(n *Node, v reflect.Value) error {
	if n.Kind != MappingNode {
		return d.fail(n, "cannot decode a %s into %s", n.Kind, v.Type())
	}
	byName := map[string]int{}
	for _, f := range fields(v.Type()) {
		byName[f.name] = f.index
	}
	seen := map[string]bool{}
	for i := 0; i < len(n.Content); i += 2 {
		k, val := n.Content[i], n.Content[i+1]
		if seen[k.Value] {
			return d.fail(k, "duplicate key %q", k.Value)
		}
		seen[k.Value] = true
		idx, ok := byName[k.Value]
		if !ok {
			if d.strict {
				return d.fail(k, "unknown field %q in %s", k.Value, v.Type())
			}
			continue
		}
		if err := d.decode(val, v.Field(idx)); err != nil {
			return err
		}
	}
	return nil
}
