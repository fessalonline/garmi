package assert

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// recorder is a TestingT that records failures instead of failing.
type recorder struct{ msgs []string }

func (r *recorder) Errorf(format string, args ...any) {
	r.msgs = append(r.msgs, fmt.Sprintf(format, args...))
}

func TestAssertions(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	wrapped := fmt.Errorf("wrap: %w", fs.ErrNotExist)
	var pathErr *fs.PathError
	n := 1
	type pair struct{ A, B int }
	tests := []struct {
		name string
		pass bool
		run  func(TestingT) bool
	}{
		{"Equal ints", true, func(t TestingT) bool { return Equal(t, 1, 1) }},
		{"Equal different types", false, func(t TestingT) bool { return Equal(t, int64(1), 1) }},
		{"Equal bytes", true, func(t TestingT) bool { return Equal(t, []byte("a"), []byte("a")) }},
		{"Equal structs", true, func(t TestingT) bool { return Equal(t, pair{1, 2}, pair{1, 2}) }},
		{"Equal maps", false, func(t TestingT) bool { return Equal(t, map[string]int{"a": 1}, map[string]int{"a": 2}) }},
		{"NotEqual", true, func(t TestingT) bool { return NotEqual(t, "a", "b") }},
		{"EqualError", true, func(t TestingT) bool { return EqualError(t, errors.New("boom"), "boom") }},
		{"EqualError nil", false, func(t TestingT) bool { return EqualError(t, nil, "boom") }},
		{"NoError", true, func(t TestingT) bool { return NoError(t, nil) }},
		{"NoError fails", false, func(t TestingT) bool { return NoError(t, errors.New("x")) }},
		{"Error", true, func(t TestingT) bool { return Error(t, errors.New("x")) }},
		{"ErrorContains", true, func(t TestingT) bool { return ErrorContains(t, wrapped, "wrap") }},
		{"ErrorContains miss", false, func(t TestingT) bool { return ErrorContains(t, wrapped, "nope") }},
		{"ErrorIs", true, func(t TestingT) bool { return ErrorIs(t, wrapped, fs.ErrNotExist) }},
		{"NotErrorIs", true, func(t TestingT) bool { return NotErrorIs(t, wrapped, fs.ErrExist) }},
		{"ErrorAs", false, func(t TestingT) bool { return ErrorAs(t, wrapped, &pathErr) }},
		{"True", true, func(t TestingT) bool { return True(t, true) }},
		{"False fails", false, func(t TestingT) bool { return False(t, true) }},
		{"Contains substring", true, func(t TestingT) bool { return Contains(t, "hello", "ell") }},
		{"Contains slice", true, func(t TestingT) bool { return Contains(t, []string{"a", "b"}, "b") }},
		{"Contains map key", true, func(t TestingT) bool { return Contains(t, map[string]int{"k": 1}, "k") }},
		{"Contains miss", false, func(t TestingT) bool { return Contains(t, []int{1}, 2) }},
		{"Contains not a list", false, func(t TestingT) bool { return Contains(t, 5, 5) }},
		{"NotContains", true, func(t TestingT) bool { return NotContains(t, "hello", "z") }},
		{"ElementsMatch", true, func(t TestingT) bool { return ElementsMatch(t, []int{1, 2, 2}, []int{2, 1, 2}) }},
		{"ElementsMatch counts", false, func(t TestingT) bool { return ElementsMatch(t, []int{1, 2, 2}, []int{1, 1, 2}) }},
		{"Len", true, func(t TestingT) bool { return Len(t, map[int]int{1: 1}, 1) }},
		{"Len wrong", false, func(t TestingT) bool { return Len(t, "abc", 2) }},
		{"Empty nil slice", true, func(t TestingT) bool { return Empty(t, []string(nil)) }},
		{"Empty zero struct", true, func(t TestingT) bool { return Empty(t, pair{}) }},
		{"Empty fails", false, func(t TestingT) bool { return Empty(t, "x") }},
		{"NotEmpty", true, func(t TestingT) bool { return NotEmpty(t, []int{1}) }},
		{"Nil typed", true, func(t TestingT) bool { return Nil(t, (*int)(nil)) }},
		{"NotNil", true, func(t TestingT) bool { return NotNil(t, &n) }},
		{"Zero", true, func(t TestingT) bool { return Zero(t, time.Duration(0)) }},
		{"Same", true, func(t TestingT) bool { return Same(t, &n, &n) }},
		{"Same copy", false, func(t TestingT) bool { m := n; return Same(t, &n, &m) }},
		{"Less", true, func(t TestingT) bool { return Less(t, 1, 2) }},
		{"Less mixed types", false, func(t TestingT) bool { return Less(t, 1, int64(2)) }},
		{"GreaterOrEqual", true, func(t TestingT) bool { return GreaterOrEqual(t, int32(2), int32(2)) }},
		{"Positive duration", true, func(t TestingT) bool { return Positive(t, time.Second) }},
		{"Positive zero", false, func(t TestingT) bool { return Positive(t, 0) }},
		{"PanicsWithValue", true, func(t TestingT) bool { return PanicsWithValue(t, "x", func() { panic("x") }) }},
		{"PanicsWithValue no panic", false, func(t TestingT) bool { return PanicsWithValue(t, "x", func() {}) }},
		{"FileExists", true, func(t TestingT) bool { return FileExists(t, file) }},
		{"FileExists on dir", false, func(t TestingT) bool { return FileExists(t, dir) }},
		{"NoFileExists", true, func(t TestingT) bool { return NoFileExists(t, filepath.Join(dir, "nope")) }},
		{"DirExists", true, func(t TestingT) bool { return DirExists(t, dir) }},
		{"NoDirExists on file", true, func(t TestingT) bool { return NoDirExists(t, file) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := &recorder{}
			got := tc.run(r)
			if got != tc.pass {
				t.Fatalf("returned %v, want %v (messages: %q)", got, tc.pass, r.msgs)
			}
			if tc.pass != (len(r.msgs) == 0) {
				t.Fatalf("pass=%v but recorded %q", tc.pass, r.msgs)
			}
		})
	}
}

func TestFailureMessages(t *testing.T) {
	tests := []struct {
		name string
		run  func(TestingT) bool
		want []string
	}{
		{"message with args", func(t TestingT) bool { return True(t, false, "row %d", 3) }, []string{"Should be true", "message: row 3"}},
		{"multi-line diff", func(t TestingT) bool { return Equal(t, "a\nb\nc", "a\nB\nc") }, []string{"--- expected", "- b", "+ B", "  a"}},
		{"values", func(t TestingT) bool { return Equal(t, 1, 2) }, []string{"expected: 1", "actual  : 2"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := &recorder{}
			tc.run(r)
			out := strings.Join(r.msgs, "\n")
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("message %q lacks %q", out, w)
				}
			}
		})
	}
}
