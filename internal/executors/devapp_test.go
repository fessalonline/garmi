package executors

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
	"github.com/fessalonline/garmi/internal/workspace"
)

func TestDevAppPatterns(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"main.go": "", "cmd/web/main.go": "", "users/repo.go": "", "users/queries.sql": "",
		"users/repo_test.go": "", "users/testdata/x.go": "", "dist/gen.go": "", "pages/x.go": "",
		"layouts/x.go": "", "islands/counter/main.go": "", "node_modules/x/y.go": "", "README.md": "",
	})
	got, err := workspace.Glob(dir, devAppPatterns)
	require.NoError(t, err)
	assert.Equal(t, []string{"cmd/web/main.go", "main.go", "users/queries.sql", "users/repo.go"}, got)
}

// syncBuffer is a bytes.Buffer safe for the app's and the supervisor's goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

const devAppMain = `package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, %q) })
	fmt.Println("listening")
	if err := http.ListenAndServe(os.Getenv("ADDR"), nil); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
`

func TestDevAppRebuildsRestartsAndSurvivesBuildErrors(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command:", err)
	}
	dir := writeFiles(t, map[string]string{
		"go.mod":          "module example.com/app\n\ngo 1.24\n",
		"cmd/app/main.go": fmt.Sprintf(devAppMain, "v1"),
	})
	addr, err := freeAddr()
	require.NoError(t, err)
	var out, log syncBuffer
	app := newDevApp(dir, "./cmd/app", []string{"ADDR=" + addr}, &out, &log)
	starts := make(chan int, 10)
	app.started = func(n int) { starts <- n }
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		app.run(ctx, 50*time.Millisecond)
		close(stopped)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
	})

	get := func() string {
		res, err := http.Get("http://" + addr + "/")
		if err != nil {
			return ""
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	waitFor := func(want string) {
		t.Helper()
		deadline := time.Now().Add(60 * time.Second)
		for get() != want {
			if time.Now().After(deadline) {
				t.Fatalf("app never served %q; log:\n%s\noutput:\n%s", want, log.String(), out.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	write := func(src string) {
		t.Helper()
		// A later modification time than the last poll saw, even on coarse clocks.
		p := filepath.Join(dir, "cmd/app/main.go")
		require.NoError(t, os.WriteFile(p, []byte(src), 0o644))
		later := time.Now().Add(2 * time.Second)
		require.NoError(t, os.Chtimes(p, later, later))
	}

	waitFor("v1")
	write(fmt.Sprintf(devAppMain, "v2"))
	waitFor("v2")

	write("package main\n\nfunc main() { this is not Go }\n")
	deadline := time.Now().Add(60 * time.Second)
	for !strings.Contains(log.String(), "build failed; the running app is unchanged") {
		if time.Now().After(deadline) {
			t.Fatalf("no build error reported; log:\n%s", log.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	assert.Contains(t, log.String(), "cmd/app/main.go")
	assert.Equal(t, "v2", get(), "a failed build keeps the running app")

	write(fmt.Sprintf(devAppMain, "v3"))
	waitFor("v3")
	assert.Equal(t, 3, strings.Count(out.String(), "listening"), "started three times")
	for want := 1; want <= 3; want++ {
		select {
		case n := <-starts:
			assert.Equal(t, want, n)
		case <-time.After(10 * time.Second):
			t.Fatalf("started hook not called for start %d", want)
		}
	}

	cancel()
	<-stopped
	assert.Equal(t, "", get(), "the app stops with the context")
}

func TestDevAppStopKillsAnAppThatIgnoresInterrupt(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("needs a sleep command:", err)
	}
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "dist", "dev"), 0o755))
	// A shell script that ignores SIGINT stands in for the built program.
	script := "#!/bin/sh\ntrap '' INT\nsleep 30\n"
	app := newDevApp(dir, ".", nil, io.Discard, io.Discard)
	require.NoError(t, os.WriteFile(filepath.Join(dir, app.bin), []byte(script), 0o755))
	app.grace = 200 * time.Millisecond
	var log syncBuffer
	app.log = &log
	require.NoError(t, app.start())
	time.Sleep(300 * time.Millisecond) // let the shell install its trap
	select {
	case <-app.done:
		t.Fatalf("the script exited early: %s", log.String())
	default:
	}
	started := time.Now()
	app.stop()
	took := time.Since(started)
	assert.GreaterOrEqual(t, took, app.grace, "it waited for the grace period")
	assert.Less(t, took, 10*time.Second, "then killed the app")
	assert.Equal(t, "", log.String(), "a stop is not reported as a crash")
	app.stop() // stopping twice is harmless
}
