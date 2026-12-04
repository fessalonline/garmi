package executors

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// devAppPatterns are the files whose change rebuilds and restarts the app. Pages, layouts and
// islands have their own watchers; tests and test data never change the running app.
var devAppPatterns = []string{
	"**/*.go", "**/*.sql",
	"!**/*_test.go", "!**/testdata/**",
	"!dist/**", "!node_modules/**", "!pages/**", "!layouts/**", "!islands/**",
}

// devApp builds a Go program, runs it, and rebuilds and restarts it when its sources change.
// A failed build keeps the running program, so a typo never takes the app down.
type devApp struct {
	dir  string    // the project directory
	main string    // the main package, e.g. ./cmd/web
	bin  string    // the binary, relative to dir
	env  []string  // extra environment for the program
	out  io.Writer // the program's output
	log  io.Writer // build errors and restart messages
	// grace is how long the program has to exit after an interrupt before it is killed.
	grace time.Duration
	// started, if set, is called in a new goroutine after each start, with the start count.
	started func(n int)

	starts int
	mu     sync.Mutex
	cmd    *exec.Cmd
	done   chan struct{} // closed when cmd has exited
}

func newDevApp(dir, main string, env []string, out, log io.Writer) *devApp {
	return &devApp{
		dir: dir, main: main, env: env, out: out, log: log,
		bin:   filepath.Join("dist", "dev", "app"+exeSuffix()),
		grace: 2 * time.Second,
	}
}

// run builds and starts the program, then rebuilds and restarts it after each change until ctx
// is cancelled, when it stops the program.
func (a *devApp) run(ctx context.Context, poll time.Duration) {
	defer a.stop()
	a.rebuild(ctx)
	pollChanges(ctx, a.dir, devAppPatterns, poll, func(changed []string) {
		fmt.Fprintf(a.log, "changed %s\n", strings.Join(changed, ", "))
		a.rebuild(ctx)
	})
}

// rebuild builds the program into a temporary file. On success it stops the running program,
// moves the new binary into place and starts it; on failure it reports the errors and keeps the
// running program.
func (a *devApp) rebuild(ctx context.Context) {
	if err := a.build(ctx); err != nil {
		if ctx.Err() == nil {
			fmt.Fprintf(a.log, "build failed; the running app is unchanged: %v\n", err)
		}
		return
	}
	a.stop()
	if err := os.Rename(filepath.Join(a.dir, a.bin+".new"), filepath.Join(a.dir, a.bin)); err != nil {
		fmt.Fprintf(a.log, "replacing %s: %v\n", a.bin, err)
		return
	}
	if err := a.start(); err != nil {
		fmt.Fprintf(a.log, "starting the app: %v\n", err)
	}
}

func (a *devApp) build(ctx context.Context) error {
	if _, err := LookPath("go"); err != nil {
		return ErrGoNotAvailable
	}
	if err := os.MkdirAll(filepath.Join(a.dir, filepath.Dir(a.bin)), 0o755); err != nil {
		return err
	}
	var stderr strings.Builder
	cmd := exec.CommandContext(ctx, "go", "build", "-o", a.bin+".new", a.main)
	cmd.Dir = a.dir
	cmd.Stdout, cmd.Stderr = &stderr, &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return fmt.Errorf("go build %s:\n%s", a.main, msg)
		}
		return fmt.Errorf("go build %s: %w", a.main, err)
	}
	return nil
}

// start runs the built program in its own process group.
func (a *devApp) start() error {
	cmd := exec.Command(filepath.Join(a.dir, a.bin))
	cmd.Dir = a.dir
	cmd.Env = append(os.Environ(), a.env...)
	cmd.Stdout, cmd.Stderr = a.out, a.out
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	a.mu.Lock()
	a.cmd, a.done = cmd, done
	a.starts++
	n := a.starts
	a.mu.Unlock()
	if a.started != nil {
		go a.started(n)
	}
	go func() {
		err := cmd.Wait()
		a.mu.Lock()
		stopping := a.cmd != cmd
		a.mu.Unlock()
		switch {
		case stopping:
		case err != nil:
			fmt.Fprintf(a.log, "app exited: %v; it restarts after the next change\n", err)
		default:
			fmt.Fprintln(a.log, "app exited; it restarts after the next change")
		}
		close(done)
	}()
	return nil
}

// stop interrupts the running program, waits up to grace for it to exit and then kills its
// process group.
func (a *devApp) stop() {
	a.mu.Lock()
	cmd, done := a.cmd, a.done
	a.cmd = nil
	a.mu.Unlock()
	if cmd == nil {
		return
	}
	select {
	case <-done:
		return
	default:
	}
	_ = interruptGroup(cmd)
	select {
	case <-done:
	case <-time.After(a.grace):
		killGroup(cmd)
		<-done
	}
	killGroup(cmd) // anything the program started that outlived it
}
