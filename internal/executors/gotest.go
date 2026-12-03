package executors

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strings"

	"github.com/fessalonline/garmi/internal/scheduler"
)

// GoTest runs `go test -json` and prints a per-package summary, plus the
// output of failing tests.
//
// Options: packages (default ["./..."]), race (bool), run (regexp).
// Watch mode is provided by `garmi run test --watch`.
type GoTest struct{}

// Name implements scheduler.Executor.
func (GoTest) Name() string { return "go-test" }

// Prepare implements scheduler.Executor.
func (GoTest) Prepare(ctx context.Context, t *scheduler.Task) (scheduler.Invocation, error) {
	if t.Project.GoModule == "" {
		return scheduler.Invocation{}, fmt.Errorf("go-test: project %s has no go.mod", t.Project.Name)
	}
	id, err := goToolchainID(ctx)
	if err != nil {
		return scheduler.Invocation{}, err
	}
	args := []string{"test", "-json"}
	if t.BoolOption("race", false) {
		args = append(args, "-race")
	}
	if r := t.Option("run", ""); r != "" {
		args = append(args, "-run", r)
	}
	args = append(args, t.StringsOption("packages", []string{"./..."})...)
	return scheduler.Invocation{Command: "go", Args: args, Dir: t.Project.Rel, Extra: []string{id}}, nil
}

// TestEvent is one line of `go test -json` output.
type TestEvent struct {
	Action  string
	Package string
	Test    string
	Elapsed float64
	Output  string
}

// Execute implements scheduler.Executor.
func (GoTest) Execute(ctx context.Context, t *scheduler.Task, inv scheduler.Invocation, out io.Writer) error {
	cmd := exec.CommandContext(ctx, inv.Command, inv.Args...)
	cmd.Dir = inv.AbsDir(t)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	sum := SummarizeTestJSON(stdout)
	waitErr := cmd.Wait()
	sum.Write(out)
	if stderr.Len() > 0 {
		io.WriteString(out, stderr.String())
	}
	if sum.Failed() || waitErr != nil {
		if waitErr == nil {
			waitErr = fmt.Errorf("tests failed")
		}
		return fmt.Errorf("go test: %d package(s) failed: %w", len(sum.FailedPackages()), waitErr)
	}
	return nil
}

// TestSummary aggregates go test -json events.
type TestSummary struct {
	pkgs   map[string]*pkgResult
	output map[string][]string // "pkg/Test" -> output lines
}

type pkgResult struct {
	action         string
	elapsed        float64
	pass, fail     int
	failedTests    []string
	skippedNoTests bool
	packageOutput  []string
}

// SummarizeTestJSON reads go test -json output.
func SummarizeTestJSON(r io.Reader) *TestSummary {
	s := &TestSummary{pkgs: map[string]*pkgResult{}, output: map[string][]string{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var e TestEvent
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if e.Package == "" {
			continue
		}
		p := s.pkgs[e.Package]
		if p == nil {
			p = &pkgResult{}
			s.pkgs[e.Package] = p
		}
		key := e.Package + "/" + e.Test
		switch e.Action {
		case "output":
			if e.Test != "" {
				s.output[key] = append(s.output[key], e.Output)
			} else {
				p.packageOutput = append(p.packageOutput, e.Output)
				if strings.Contains(e.Output, "[no test files]") {
					p.skippedNoTests = true
				}
			}
		case "pass", "fail", "skip":
			if e.Test == "" {
				p.action, p.elapsed = e.Action, e.Elapsed
			} else if e.Action == "pass" {
				p.pass++
			} else if e.Action == "fail" {
				p.fail++
				p.failedTests = append(p.failedTests, e.Test)
			}
		}
	}
	return s
}

// Failed reports whether any package failed.
func (s *TestSummary) Failed() bool { return len(s.FailedPackages()) > 0 }

// FailedPackages returns failing package paths, sorted.
func (s *TestSummary) FailedPackages() []string {
	var out []string
	for name, p := range s.pkgs {
		if p.action == "fail" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// Write prints one line per package and the output of failing tests.
func (s *TestSummary) Write(w io.Writer) {
	names := make([]string, 0, len(s.pkgs))
	for n := range s.pkgs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		p := s.pkgs[n]
		switch {
		case p.skippedNoTests:
			fmt.Fprintf(w, "?    %s [no test files]\n", n)
		case p.action == "fail":
			fmt.Fprintf(w, "FAIL %s (%d passed, %d failed)\n", n, p.pass, p.fail)
			for _, t := range p.failedTests {
				fmt.Fprintf(w, "  --- FAIL %s\n", t)
				for _, line := range s.output[n+"/"+t] {
					fmt.Fprintf(w, "      %s", line)
				}
			}
			if len(p.failedTests) == 0 {
				for _, line := range p.packageOutput {
					fmt.Fprintf(w, "      %s", line)
				}
			}
		default:
			fmt.Fprintf(w, "ok   %s (%d tests)\n", n, p.pass)
		}
	}
}
