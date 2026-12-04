package require

import (
	"fmt"
	"testing"
)

type recorder struct {
	msgs    []string
	stopped bool
}

func (r *recorder) Errorf(format string, args ...any) {
	r.msgs = append(r.msgs, fmt.Sprintf(format, args...))
}
func (r *recorder) FailNow() { r.stopped = true }

func TestRequireStopsOnFailure(t *testing.T) {
	tests := []struct {
		name string
		run  func(TestingT)
		stop bool
	}{
		{"pass", func(t TestingT) { Equal(t, 1, 1) }, false},
		{"fail", func(t TestingT) { Equal(t, 1, 2) }, true},
		{"no error", func(t TestingT) { NoError(t, nil) }, false},
		{"contains miss", func(t TestingT) { Contains(t, "abc", "z", "context %s", "here") }, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := &recorder{}
			tc.run(r)
			if r.stopped != tc.stop {
				t.Fatalf("stopped = %v, want %v (%q)", r.stopped, tc.stop, r.msgs)
			}
		})
	}
}
