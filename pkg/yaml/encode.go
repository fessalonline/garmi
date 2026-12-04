package yaml

import (
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Marshal encodes v as a YAML document with two-space indentation. Struct fields are written in
// declaration order and map keys sorted. Quoting follows yaml.v3: strings that would read back
// as another type, here or in YAML 1.1 (yes, on, 1_000), are double-quoted, other strings that
// need quotes are single-quoted. Unlike yaml.v3, which writes a block scalar, strings with line
// breaks or control characters are double-quoted with escapes.
func Marshal(v any) ([]byte, error) {
	var b strings.Builder
	if err := encodeBlock(&b, reflect.ValueOf(v), 0, false); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

func deref(v reflect.Value) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}

type entry struct {
	key string
	val reflect.Value
}

func entries(v reflect.Value) ([]entry, error) {
	var out []entry
	switch v.Kind() {
	case reflect.Struct:
		for _, f := range fields(v.Type()) {
			fv := v.Field(f.index)
			if f.omitEmpty && fv.IsZero() {
				continue
			}
			out = append(out, entry{f.name, fv})
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			ks, err := scalarText(k)
			if err != nil {
				return nil, err
			}
			out = append(out, entry{ks, v.MapIndex(k)})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	}
	return out, nil
}

// isCollection reports whether v is written as a block mapping or sequence, and whether it is
// empty (then it is written in flow style, {} or []).
func isCollection(v reflect.Value) (coll, empty bool) {
	switch v.Kind() {
	case reflect.Struct:
		return true, len(fields(v.Type())) == 0
	case reflect.Map, reflect.Slice, reflect.Array:
		return true, v.Len() == 0
	}
	return false, false
}

// encodeBlock writes v as the content of a document, mapping value or sequence item. inline
// means the first line continues one already started ("- ").
func encodeBlock(b *strings.Builder, v reflect.Value, indent int, inline bool) error {
	v = deref(v)
	pad := strings.Repeat(" ", indent)
	first := func() string {
		if inline {
			inline = false
			return ""
		}
		return pad
	}
	if !v.IsValid() {
		b.WriteString("null\n")
		return nil
	}
	coll, empty := isCollection(v)
	switch {
	case coll && empty && (v.Kind() == reflect.Slice || v.Kind() == reflect.Array):
		b.WriteString("[]\n")
	case coll && empty:
		b.WriteString("{}\n")
	case v.Kind() == reflect.Slice || v.Kind() == reflect.Array:
		for i := range v.Len() {
			b.WriteString(first() + "- ")
			if err := encodeBlock(b, v.Index(i), indent+2, true); err != nil {
				return err
			}
		}
	case coll:
		es, err := entries(v)
		if err != nil {
			return err
		}
		for _, e := range es {
			b.WriteString(first() + quote(e.key) + ":")
			ev := deref(e.val)
			if c, empty := isCollection(ev); c && !empty {
				b.WriteString("\n")
				if err := encodeBlock(b, ev, indent+2, false); err != nil {
					return err
				}
				continue
			}
			b.WriteString(" ")
			if err := encodeBlock(b, ev, indent+2, true); err != nil {
				return err
			}
		}
	default:
		s, err := scalarText(v)
		if err != nil {
			return err
		}
		if v.Kind() == reflect.String {
			s = quote(s)
		}
		b.WriteString(s + "\n")
	}
	return nil
}

func scalarText(v reflect.Value) (string, error) {
	switch v.Kind() {
	case reflect.String:
		return v.String(), nil
	case reflect.Bool:
		return strconv.FormatBool(v.Bool()), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10), nil
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'g', -1, v.Type().Bits()), nil
	}
	return "", fmt.Errorf("yaml: cannot encode %s", v.Type())
}

// quote returns s as a plain, single-quoted or double-quoted scalar.
func quote(s string) string {
	if s == "" {
		return `""`
	}
	for _, r := range s {
		if r == '\n' || r == '\t' || !unicode.IsPrint(r) {
			return strconv.Quote(s)
		}
	}
	n := &Node{Value: s}
	resolve(n)
	if n.Tag != StrTag || yaml11.MatchString(s) {
		return strconv.Quote(s)
	}
	if needsQuotes(s) {
		return "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return s
}

// yaml11 matches plain scalars that YAML 1.1 readers take as booleans or numbers.
var yaml11 = regexp.MustCompile(`^(y|Y|yes|Yes|YES|n|N|no|No|NO|on|On|ON|off|Off|OFF)$|^[-+]?[0-9][0-9_]*(\.[0-9_]*)?$`)

// needsQuotes reports whether s would not read back as the same plain scalar.
func needsQuotes(s string) bool {
	if strings.TrimSpace(s) != s || strings.HasPrefix(s, "---") || strings.HasPrefix(s, "...") {
		return true
	}
	if strings.ContainsAny(s[:1], ",[]{}#&*!|>'\"%@`") {
		return true
	}
	if (s[0] == '-' || s[0] == '?' || s[0] == ':') && (len(s) == 1 || s[1] == ' ') {
		return true
	}
	n, err := Parse([]byte("k: " + s + "\n"))
	if err != nil || n == nil || len(n.Content) != 2 {
		return true
	}
	v := n.Content[1]
	return v.Kind != ScalarNode || v.Style != 0 || v.Value != s
}
