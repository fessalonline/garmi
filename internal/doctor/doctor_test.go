package doctor

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mfessal/garmi/pkg/tsmap"
)

type fakeProber struct {
	installed map[string]string // bin -> output
}

func (f fakeProber) LookPath(name string) (string, error) {
	if _, ok := f.installed[name]; ok {
		return "/usr/bin/" + name, nil
	}
	return "", fmt.Errorf("%s: %w", name, exec.ErrNotFound)
}

func (f fakeProber) Output(_ context.Context, name string, _ ...string) (string, error) {
	return f.installed[name], nil
}

func find(rs []Result, name string) Result {
	for _, r := range rs {
		if r.Name == name {
			return r
		}
	}
	return Result{}
}

func TestDoctor(t *testing.T) {
	orig := LocateTypeScript
	t.Cleanup(func() { LocateTypeScript = orig })
	LocateTypeScript = func() (string, string, error) { return "", "", tsmap.ErrTsgoNotInstalled }
	rs := Run(context.Background(), fakeProber{installed: map[string]string{
		"go": "go1.26.1", "git": "git version 2.43.0", "tinygo": "tinygo version 0.34.0 linux/amd64",
	}})
	assert.Equal(t, OK, find(rs, "Go").Status)
	assert.Equal(t, "1.26.1", find(rs, "Go").Version)
	assert.Equal(t, "0.34.0", find(rs, "TinyGo").Version)
	gq := find(rs, "gqlgen")
	assert.Equal(t, OK, gq.Status)
	assert.Contains(t, gq.Detail, "go run github.com/99designs/gqlgen@v0.17.98")
	ts := find(rs, "TypeScript 7.1 (tsgo)")
	assert.Equal(t, Missing, ts.Status)
	assert.Contains(t, ts.Detail, "script: ts")

	var out bytes.Buffer
	assert.True(t, Print(&out, rs), "optional tools missing is not a failure")
	assert.Contains(t, out.String(), "✓ Go")
}

func TestDoctorFailsOnOldOrMissingGo(t *testing.T) {
	rs := Run(context.Background(), fakeProber{installed: map[string]string{"go": "go1.22.5", "git": "git version 2"}})
	assert.Equal(t, Fail, find(rs, "Go").Status)
	assert.False(t, Print(&bytes.Buffer{}, rs))

	rs = Run(context.Background(), fakeProber{installed: map[string]string{}})
	assert.Equal(t, Fail, find(rs, "Go").Status)
	assert.Equal(t, Missing, find(rs, "gqlgen").Status, "no PATH binary and no go to run the pinned version")
}

func TestAtLeast(t *testing.T) {
	assert.True(t, atLeast("1.26.0", "1.24"))
	assert.True(t, atLeast("1.24", "1.24"))
	assert.False(t, atLeast("1.23.9", "1.24"))
	assert.True(t, atLeast("1.30rc1", "1.24"))
}
