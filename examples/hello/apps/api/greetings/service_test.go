package greetings

import "testing"

func TestHello(t *testing.T) {
	if got := NewService().Hello(); got != "hello from greetings (via shared)" {
		t.Fatalf("Hello() = %q", got)
	}
}
