package shared

import "testing"

func TestName(t *testing.T) {
	if Name() != "shared" {
		t.Fatal(Name())
	}
}
