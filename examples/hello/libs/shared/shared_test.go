package shared

import "testing"

func TestName(t *testing.T) {
	if Name() != "shared" {
		t.Fatal(Name())
	}
}

func TestTagline(t *testing.T) {
	if Tagline() == "" {
		t.Fatal("empty tagline")
	}
}
