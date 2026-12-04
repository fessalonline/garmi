// Package assert has the test assertions Garmi's tests use, built on the
// standard library (ADR 0009). Every function reports a failure with
// t.Errorf and returns whether the check passed, so a test continues; the
// require package stops the test instead. The names and signatures follow
// the common Go assertion style: the testing.T first, then expected before
// actual, then an optional message (a format string and its arguments).
package assert

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
)

// TestingT is the part of *testing.T the assertions use.
type TestingT interface {
	Errorf(format string, args ...any)
}

type helper interface{ Helper() }

// Fail reports a failure with an optional message and returns false.
func Fail(t TestingT, failure string, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if msg := message(msgAndArgs...); msg != "" {
		failure += "\nmessage: " + msg
	}
	t.Errorf("\n%s", failure)
	return false
}

func message(msgAndArgs ...any) string {
	switch len(msgAndArgs) {
	case 0:
		return ""
	case 1:
		if s, ok := msgAndArgs[0].(string); ok {
			return s
		}
		return fmt.Sprintf("%+v", msgAndArgs[0])
	default:
		if f, ok := msgAndArgs[0].(string); ok {
			return fmt.Sprintf(f, msgAndArgs[1:]...)
		}
		parts := make([]string, len(msgAndArgs))
		for i, a := range msgAndArgs {
			parts[i] = fmt.Sprint(a)
		}
		return strings.Join(parts, " ")
	}
}

// ObjectsAreEqual reports whether expected and actual are equal: byte slices
// by content, everything else with reflect.DeepEqual.
func ObjectsAreEqual(expected, actual any) bool {
	if expected == nil || actual == nil {
		return expected == actual
	}
	e, ok1 := expected.([]byte)
	a, ok2 := actual.([]byte)
	if ok1 && ok2 {
		return bytes.Equal(e, a)
	}
	return reflect.DeepEqual(expected, actual)
}

// Equal checks that expected and actual are equal.
func Equal(t TestingT, expected, actual any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if ObjectsAreEqual(expected, actual) {
		return true
	}
	return Fail(t, "Not equal:\n"+describeDiff(expected, actual), msgAndArgs...)
}

// NotEqual checks that expected and actual differ.
func NotEqual(t TestingT, expected, actual any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if !ObjectsAreEqual(expected, actual) {
		return true
	}
	return Fail(t, fmt.Sprintf("Should not be: %#v", actual), msgAndArgs...)
}

func describeDiff(expected, actual any) string {
	es, eok := expected.(string)
	as, aok := actual.(string)
	if eok && aok && (strings.Contains(es, "\n") || strings.Contains(as, "\n")) {
		return "--- expected\n+++ actual\n" + lineDiff(es, as)
	}
	return fmt.Sprintf("expected: %#v\nactual  : %#v", expected, actual)
}

// lineDiff is a minimal line diff (longest common subsequence).
func lineDiff(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	lcs := make([][]int, len(x)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(y)+1)
	}
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out strings.Builder
	i, j := 0, 0
	for i < len(x) || j < len(y) {
		switch {
		case i < len(x) && j < len(y) && x[i] == y[j]:
			out.WriteString("  " + x[i] + "\n")
			i, j = i+1, j+1
		case j < len(y) && (i == len(x) || lcs[i][j+1] >= lcs[i+1][j]):
			out.WriteString("+ " + y[j] + "\n")
			j++
		default:
			out.WriteString("- " + x[i] + "\n")
			i++
		}
	}
	return out.String()
}

// EqualError checks that err is not nil and its message is exactly msg.
func EqualError(t TestingT, err error, msg string, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if err == nil {
		return Fail(t, fmt.Sprintf("An error is expected but got nil.\nexpected: %q", msg), msgAndArgs...)
	}
	if err.Error() != msg {
		return Fail(t, fmt.Sprintf("Error message not equal:\nexpected: %q\nactual  : %q", msg, err.Error()), msgAndArgs...)
	}
	return true
}

// NoError checks that err is nil.
func NoError(t TestingT, err error, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if err == nil {
		return true
	}
	return Fail(t, fmt.Sprintf("Received unexpected error:\n%+v", err), msgAndArgs...)
}

// Error checks that err is not nil.
func Error(t TestingT, err error, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if err != nil {
		return true
	}
	return Fail(t, "An error is expected but got nil.", msgAndArgs...)
}

// ErrorContains checks that err is not nil and its message contains substr.
func ErrorContains(t TestingT, err error, substr string, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if err == nil {
		return Fail(t, fmt.Sprintf("An error is expected but got nil.\nexpected to contain: %q", substr), msgAndArgs...)
	}
	if !strings.Contains(err.Error(), substr) {
		return Fail(t, fmt.Sprintf("Error %q does not contain %q", err.Error(), substr), msgAndArgs...)
	}
	return true
}

// ErrorIs checks that errors.Is(err, target).
func ErrorIs(t TestingT, err, target error, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if errors.Is(err, target) {
		return true
	}
	return Fail(t, fmt.Sprintf("Target error should be in err chain:\nexpected: %v\nin chain: %v", target, err), msgAndArgs...)
}

// NotErrorIs checks that !errors.Is(err, target).
func NotErrorIs(t TestingT, err, target error, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if !errors.Is(err, target) {
		return true
	}
	return Fail(t, fmt.Sprintf("Target error should not be in err chain:\nfound: %v\nin chain: %v", target, err), msgAndArgs...)
}

// ErrorAs checks that errors.As(err, target).
func ErrorAs(t TestingT, err error, target any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if errors.As(err, target) {
		return true
	}
	return Fail(t, fmt.Sprintf("Should be in error chain:\nexpected: %s\nin chain: %v", reflect.TypeOf(target).Elem(), err), msgAndArgs...)
}

// True checks that value is true.
func True(t TestingT, value bool, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if value {
		return true
	}
	return Fail(t, "Should be true", msgAndArgs...)
}

// False checks that value is false.
func False(t TestingT, value bool, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if !value {
		return true
	}
	return Fail(t, "Should be false", msgAndArgs...)
}

// containsElement reports whether list (a string, array, slice or map)
// contains element: a substring, an element, or a map key.
func containsElement(list, element any) (ok, found bool) {
	if s, isStr := list.(string); isStr {
		e, eok := element.(string)
		if !eok {
			return false, false
		}
		return true, strings.Contains(s, e)
	}
	v := reflect.ValueOf(list)
	switch v.Kind() {
	case reflect.Array, reflect.Slice:
		for i := range v.Len() {
			if ObjectsAreEqual(v.Index(i).Interface(), element) {
				return true, true
			}
		}
		return true, false
	case reflect.Map:
		for _, k := range v.MapKeys() {
			if ObjectsAreEqual(k.Interface(), element) {
				return true, true
			}
		}
		return true, false
	}
	return false, false
}

// Contains checks that s contains contains: a substring of a string, an
// element of an array or slice, or a key of a map.
func Contains(t TestingT, s, contains any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	ok, found := containsElement(s, contains)
	if !ok {
		return Fail(t, fmt.Sprintf("%#v could not be applied builtin len()", s), msgAndArgs...)
	}
	if !found {
		return Fail(t, fmt.Sprintf("%#v does not contain %#v", s, contains), msgAndArgs...)
	}
	return true
}

// NotContains checks that s does not contain contains (see Contains).
func NotContains(t TestingT, s, contains any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	ok, found := containsElement(s, contains)
	if !ok {
		return Fail(t, fmt.Sprintf("%#v could not be applied builtin len()", s), msgAndArgs...)
	}
	if found {
		return Fail(t, fmt.Sprintf("%#v should not contain %#v", s, contains), msgAndArgs...)
	}
	return true
}

// ElementsMatch checks that two lists have the same elements, in any order.
func ElementsMatch(t TestingT, listA, listB any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	a, b := reflect.ValueOf(listA), reflect.ValueOf(listB)
	if !isList(a) || !isList(b) {
		return Fail(t, fmt.Sprintf("ElementsMatch needs two arrays or slices, got %T and %T", listA, listB), msgAndArgs...)
	}
	used := make([]bool, b.Len())
	var extraA []any
	for i := range a.Len() {
		found := false
		for j := range b.Len() {
			if !used[j] && ObjectsAreEqual(a.Index(i).Interface(), b.Index(j).Interface()) {
				used[j], found = true, true
				break
			}
		}
		if !found {
			extraA = append(extraA, a.Index(i).Interface())
		}
	}
	var extraB []any
	for j := range b.Len() {
		if !used[j] {
			extraB = append(extraB, b.Index(j).Interface())
		}
	}
	if len(extraA) == 0 && len(extraB) == 0 {
		return true
	}
	return Fail(t, fmt.Sprintf("Elements differ:\nonly in A: %#v\nonly in B: %#v\nA: %#v\nB: %#v", extraA, extraB, listA, listB), msgAndArgs...)
}

func isList(v reflect.Value) bool {
	return v.Kind() == reflect.Array || v.Kind() == reflect.Slice
}

// Len checks that object (string, array, slice, map or channel) has length n.
func Len(t TestingT, object any, length int, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	v := reflect.ValueOf(object)
	switch v.Kind() {
	case reflect.String, reflect.Array, reflect.Slice, reflect.Map, reflect.Chan:
		if v.Len() == length {
			return true
		}
		return Fail(t, fmt.Sprintf("%#v should have %d item(s), but has %d", object, length, v.Len()), msgAndArgs...)
	}
	return Fail(t, fmt.Sprintf("%#v could not be applied builtin len()", object), msgAndArgs...)
}

// isEmpty reports whether object is nil, a zero value, or has length 0; a
// pointer is empty when it is nil or points to an empty value.
func isEmpty(object any) bool {
	if object == nil {
		return true
	}
	v := reflect.ValueOf(object)
	switch v.Kind() {
	case reflect.String, reflect.Array, reflect.Slice, reflect.Map, reflect.Chan:
		return v.Len() == 0
	case reflect.Pointer:
		if v.IsNil() {
			return true
		}
		return isEmpty(v.Elem().Interface())
	}
	return v.IsZero()
}

// Empty checks that object is empty: nil, a zero value or length 0.
func Empty(t TestingT, object any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if isEmpty(object) {
		return true
	}
	return Fail(t, fmt.Sprintf("Should be empty, but was %#v", object), msgAndArgs...)
}

// NotEmpty checks that object is not empty (see Empty).
func NotEmpty(t TestingT, object any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if !isEmpty(object) {
		return true
	}
	return Fail(t, fmt.Sprintf("Should NOT be empty, but was %#v", object), msgAndArgs...)
}

func isNil(object any) bool {
	if object == nil {
		return true
	}
	v := reflect.ValueOf(object)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice, reflect.UnsafePointer:
		return v.IsNil()
	}
	return false
}

// Nil checks that object is nil, including a typed nil.
func Nil(t TestingT, object any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if isNil(object) {
		return true
	}
	return Fail(t, fmt.Sprintf("Expected nil, but got: %#v", object), msgAndArgs...)
}

// NotNil checks that object is not nil.
func NotNil(t TestingT, object any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if !isNil(object) {
		return true
	}
	return Fail(t, "Expected value not to be nil.", msgAndArgs...)
}

// Zero checks that i is the zero value of its type.
func Zero(t TestingT, i any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	if i == nil || reflect.ValueOf(i).IsZero() {
		return true
	}
	return Fail(t, fmt.Sprintf("Should be zero, but was %#v", i), msgAndArgs...)
}

// Same checks that expected and actual are pointers to the same object.
func Same(t TestingT, expected, actual any, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	e, a := reflect.ValueOf(expected), reflect.ValueOf(actual)
	if e.Kind() == reflect.Pointer && a.Kind() == reflect.Pointer && e.Type() == a.Type() && e.Pointer() == a.Pointer() {
		return true
	}
	return Fail(t, fmt.Sprintf("Not same:\nexpected: %p %#v\nactual  : %p %#v", expected, expected, actual, actual), msgAndArgs...)
}

// compare orders two values of the same integer, float or string kind.
func compare(a, b any) (int, bool) {
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Type() != vb.Type() {
		return 0, false
	}
	switch va.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return cmp.Compare(va.Int(), vb.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return cmp.Compare(va.Uint(), vb.Uint()), true
	case reflect.Float32, reflect.Float64:
		return cmp.Compare(va.Float(), vb.Float()), true
	case reflect.String:
		return cmp.Compare(va.String(), vb.String()), true
	}
	return 0, false
}

func ordered(t TestingT, e1, e2 any, ok func(int) bool, rel string, msgAndArgs ...any) bool {
	if h, isH := t.(helper); isH {
		h.Helper()
	}
	c, comparable := compare(e1, e2)
	if !comparable {
		return Fail(t, fmt.Sprintf("Cannot compare %T and %T", e1, e2), msgAndArgs...)
	}
	if ok(c) {
		return true
	}
	return Fail(t, fmt.Sprintf("\"%v\" is not %s \"%v\"", e1, rel, e2), msgAndArgs...)
}

// Less checks that e1 < e2 (integers, floats or strings of one type).
func Less(t TestingT, e1, e2 any, msgAndArgs ...any) bool {
	return ordered(t, e1, e2, func(c int) bool { return c < 0 }, "less than", msgAndArgs...)
}

// GreaterOrEqual checks that e1 >= e2.
func GreaterOrEqual(t TestingT, e1, e2 any, msgAndArgs ...any) bool {
	return ordered(t, e1, e2, func(c int) bool { return c >= 0 }, "greater than or equal to", msgAndArgs...)
}

// Positive checks that e > 0.
func Positive(t TestingT, e any, msgAndArgs ...any) bool {
	return ordered(t, e, reflect.Zero(reflect.TypeOf(e)).Interface(), func(c int) bool { return c > 0 }, "greater than", msgAndArgs...)
}

// PanicsWithValue checks that f panics with expected.
func PanicsWithValue(t TestingT, expected any, f func(), msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	panicked, value := didPanic(f)
	if !panicked {
		return Fail(t, "func should panic", msgAndArgs...)
	}
	if !ObjectsAreEqual(expected, value) {
		return Fail(t, fmt.Sprintf("func should panic with value: %#v\npanic value: %#v", expected, value), msgAndArgs...)
	}
	return true
}

func didPanic(f func()) (panicked bool, value any) {
	panicked = true
	defer func() { value = recover() }()
	f()
	panicked = false
	return panicked, value
}

// FileExists checks that path exists and is not a directory.
func FileExists(t TestingT, path string, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Fail(t, fmt.Sprintf("unable to find file %q: %v", path, err), msgAndArgs...)
	}
	if info.IsDir() {
		return Fail(t, fmt.Sprintf("%q is a directory", path), msgAndArgs...)
	}
	return true
}

// NoFileExists checks that path does not exist as a file (a directory is fine).
func NoFileExists(t TestingT, path string, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	info, err := os.Lstat(path)
	if err != nil || info.IsDir() {
		return true
	}
	return Fail(t, fmt.Sprintf("file %q exists", path), msgAndArgs...)
}

// DirExists checks that path exists and is a directory.
func DirExists(t TestingT, path string, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Fail(t, fmt.Sprintf("unable to find directory %q: %v", path, err), msgAndArgs...)
	}
	if !info.IsDir() {
		return Fail(t, fmt.Sprintf("%q is a file", path), msgAndArgs...)
	}
	return true
}

// NoDirExists checks that path does not exist as a directory (a file is fine).
func NoDirExists(t TestingT, path string, msgAndArgs ...any) bool {
	if h, ok := t.(helper); ok {
		h.Helper()
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return true
	}
	return Fail(t, fmt.Sprintf("directory %q exists", path), msgAndArgs...)
}
