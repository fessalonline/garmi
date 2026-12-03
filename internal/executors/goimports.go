package executors

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// ToolGoimports formats Go files and fixes their imports. It is a pinned
// tool run from PATH or a cached build, never imported (ADR 0007).
var ToolGoimports = Tool{Binary: "goimports", Package: "golang.org/x/tools/cmd/goimports", Version: "v0.53.0"}

// ErrGoimportsNotAvailable is returned when goimports can be neither found
// nor installed.
var ErrGoimportsNotAvailable = errors.New("goimports is not available: put it on PATH, or install the pinned build with `go install golang.org/x/tools/cmd/goimports@v0.53.0` (garmi fmt installs it into the user cache on first use when the go command is available)")

// skipDirs are never formatted.
var skipDirs = map[string]bool{"vendor": true, "testdata": true, "dist": true, "node_modules": true}

// GoFiles lists the hand-written .go files under dir, skipping generated
// files (see Generated), vendor, testdata, dist, node_modules and
// directories whose name starts with "." or "_".
func GoFiles(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			n := d.Name()
			if p != dir && (skipDirs[n] || strings.HasPrefix(n, ".") || strings.HasPrefix(n, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".go") && !Generated(p) {
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

var generatedHeader = regexp.MustCompile(`(?m)^// Code generated .* DO NOT EDIT\.$`)

// Generated reports whether a Go file carries the standard "Code generated
// … DO NOT EDIT." comment before its package clause. Such files belong to
// their generator (wire_gen.go, module_gen.go, sqlc output) and are not
// reformatted.
func Generated(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 4096)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	if i := bytes.Index(head, []byte("\npackage ")); i >= 0 {
		head = head[:i]
	}
	return generatedHeader.Match(head)
}

// GoimportsCommand returns how to run goimports. With install, a missing
// binary is installed into the user cache first (Tool.Ensure); without it,
// only a binary on PATH or an earlier cached build is used, and a missing
// one is ErrGoimportsNotAvailable.
func GoimportsCommand(ctx context.Context, out io.Writer, install bool) ([]string, error) {
	t := ToolGoimports
	if p, err := LookPath(t.Binary); err == nil {
		return []string{p}, nil
	}
	if p, ok := t.cached(); ok {
		return []string{p}, nil
	}
	if !install {
		return nil, ErrGoimportsNotAvailable
	}
	cmd, err := t.Ensure(ctx, out)
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrGoimportsNotAvailable, err)
	}
	return cmd, nil
}

// RunGoimports runs goimports on files: with check it lists the files whose
// formatting or imports would change (-l) and writes nothing; otherwise it
// rewrites them in place (-w). It returns the listed files.
func RunGoimports(ctx context.Context, command, files []string, check bool) ([]string, error) {
	flag := "-w"
	if check {
		flag = "-l"
	}
	var listed []string
	const batch = 200
	for i := 0; i < len(files); i += batch {
		chunk := files[i:min(i+batch, len(files))]
		args := append(append(append([]string{}, command[1:]...), flag), chunk...)
		cmd := exec.CommandContext(ctx, command[0], args...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			return listed, fmt.Errorf("goimports: %w: %s", err, strings.TrimSpace(stderr.String()))
		}
		for _, l := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
			if l != "" {
				listed = append(listed, l)
			}
		}
	}
	return listed, nil
}
