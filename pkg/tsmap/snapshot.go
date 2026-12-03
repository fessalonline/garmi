package tsmap

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// ErrTsgoNotInstalled is returned when the TypeScript 7.1 toolchain (the
// native tsgo compiler and its `typescript/sync` API, plus Node.js to host
// the API client) cannot be found.
var ErrTsgoNotInstalled = errors.New("TypeScript 7.1 (tsgo) is not installed: run `npm install --save-dev typescript@^7.1` in the workspace (Node.js required), or set GARMI_TYPESCRIPT to a typescript>=7.1 package directory; to skip TypeScript checking, pass --no-typecheck")

//go:embed helper.mjs
var helperSource string

// MinVersion is the oldest TypeScript release with the snapshot API.
const MinVersion = "7.1"

// Toolchain locates the TypeScript 7.1 installation used by the mapper.
type Toolchain struct {
	// Node is the node executable that hosts the typescript/sync client.
	Node string
	// TypeScriptDir is the typescript package directory.
	TypeScriptDir string
	// Version is the typescript package version.
	Version string
	// Tsgo optionally overrides the native compiler (GARMI_TSGO), e.g. the
	// tsgo binary of @typescript/native-preview.
	Tsgo string
}

// LookPath is exec.LookPath, replaceable in tests.
var LookPath = exec.LookPath

// Locate finds Node.js and a typescript>=7.1 package: GARMI_TYPESCRIPT if
// set, otherwise node_modules/typescript in dir or a parent of dir, up to
// and including stop (the workspace root). Every failure wraps
// ErrTsgoNotInstalled.
func Locate(dir, stop string) (*Toolchain, error) {
	node, err := LookPath("node")
	if err != nil {
		return nil, fmt.Errorf("%w (node was not found on PATH)", ErrTsgoNotInstalled)
	}
	tc := &Toolchain{Node: node, Tsgo: os.Getenv("GARMI_TSGO")}
	var candidates []string
	if env := os.Getenv("GARMI_TYPESCRIPT"); env != "" {
		candidates = []string{env}
	} else {
		dir, _ = filepath.Abs(dir)
		stop, _ = filepath.Abs(stop)
		for d := dir; ; d = filepath.Dir(d) {
			candidates = append(candidates, filepath.Join(d, "node_modules", "typescript"))
			if d == stop || filepath.Dir(d) == d {
				break
			}
		}
	}
	var found []string
	for _, c := range candidates {
		v, err := packageVersion(c)
		if err != nil {
			continue
		}
		if versionAtLeast(v, MinVersion) {
			tc.TypeScriptDir, tc.Version = c, v
			return tc, nil
		}
		found = append(found, fmt.Sprintf("%s is %s", c, v))
	}
	if len(found) > 0 {
		return nil, fmt.Errorf("%w (found %s; need >= %s)", ErrTsgoNotInstalled, strings.Join(found, ", "), MinVersion)
	}
	return nil, ErrTsgoNotInstalled
}

func packageVersion(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", err
	}
	var pkg struct{ Version string }
	if err := json.Unmarshal(b, &pkg); err != nil {
		return "", err
	}
	return pkg.Version, nil
}

// versionAtLeast compares the numeric major.minor of v with min; prerelease
// builds of the minimum version (7.1.0-beta) qualify.
func versionAtLeast(v, min string) bool {
	parse := func(s string) (int, int) {
		parts := strings.SplitN(s, ".", 3)
		minor := 0
		if len(parts) > 1 {
			minor = leadingInt(parts[1])
		}
		return leadingInt(parts[0]), minor
	}
	am, an := parse(v)
	bm, bn := parse(min)
	if am != bm {
		return am > bm
	}
	return an >= bn
}

func leadingInt(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	v, _ := strconv.Atoi(s[:n])
	return v
}

// Session is a running mapper process: a Node.js host for the TypeScript 7.1
// snapshot API. It keeps one snapshot alive and updates it incrementally as
// virtual files change. Methods are safe for concurrent use.
type Session struct {
	tc    *Toolchain
	cmd   *exec.Cmd
	stdin io.WriteCloser
	out   *bufio.Reader
	mu    sync.Mutex
	next  int
	errs  *strings.Builder
}

// Start launches the mapper process. cwd is the compiler's current
// directory (the project root).
func Start(ctx context.Context, tc *Toolchain, cwd string) (*Session, error) {
	cmd := exec.CommandContext(ctx, tc.Node, "--input-type=module", "-e", helperSource, "--", tc.TypeScriptDir, cwd, tc.Tsgo)
	cmd.Dir = cwd
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	errs := &strings.Builder{}
	cmd.Stderr = &lockedWriter{w: errs}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting TypeScript mapper: %w", err)
	}
	s := &Session{tc: tc, cmd: cmd, stdin: stdin, out: bufio.NewReaderSize(stdout, 1<<20), errs: errs}
	var v struct{ Typescript string }
	if err := s.call("version", nil, &v); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// Toolchain returns the toolchain the session runs.
func (s *Session) Toolchain() *Toolchain { return s.tc }

func (s *Session) call(method string, params, result any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	req, err := json.Marshal(map[string]any{"id": s.next, "method": method, "params": params})
	if err != nil {
		return err
	}
	if _, err := s.stdin.Write(append(req, '\n')); err != nil {
		return fmt.Errorf("TypeScript mapper is not running: %w%s", err, s.stderr())
	}
	line, err := s.out.ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("TypeScript mapper exited: %w%s", err, s.stderr())
	}
	var resp struct {
		ID     int             `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.Unmarshal(line, &resp); err != nil {
		return fmt.Errorf("TypeScript mapper: bad response %q: %w", line, err)
	}
	if resp.Error != "" {
		return fmt.Errorf("TypeScript mapper: %s: %s", method, firstLine(resp.Error))
	}
	if resp.ID != s.next {
		return fmt.Errorf("TypeScript mapper: response %d for request %d", resp.ID, s.next)
	}
	if result != nil {
		return json.Unmarshal(resp.Result, result)
	}
	return nil
}

func (s *Session) stderr() string {
	msg := strings.TrimSpace(s.errs.String())
	if msg == "" {
		return ""
	}
	return ": " + firstLine(msg)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// Close stops the mapper process.
func (s *Session) Close() error {
	_ = s.stdin.Close()
	return s.cmd.Wait()
}

// RawDiagnostic is a diagnostic as the TypeScript API reports it, in the
// coordinates of the file it names (0-based line, UTF-16 character).
type RawDiagnostic struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	Character int    `json:"character"`
	Code      int    `json:"code"`
	Category  int    `json:"category"`
	Text      string `json:"text"`
}

// VirtualFile is an in-memory file presented to the compiler.
type VirtualFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// CompilerOptions are TypeScript raw compiler options; enum-valued options
// take their numeric values.
type CompilerOptions map[string]any

// Enum values of TypeScript 7.1 compiler options used by Garmi.
const (
	TargetES2017    = 4
	TargetES2022    = 9
	ModuleCommonJS  = 1
	ModuleESNext    = 99
	ResolverBundler = 100
)

// DefaultCheckOptions are used to type-check pages and standalone .ts files.
var DefaultCheckOptions = CompilerOptions{
	"strict": true, "noEmit": true, "skipLibCheck": true,
	"target": TargetES2022, "module": ModuleESNext, "moduleResolution": ResolverBundler,
}

// Check updates the virtual files and returns diagnostics for roots. The
// snapshot is reused while roots and options are unchanged; only changed
// virtual files are invalidated.
func (s *Session) Check(files []VirtualFile, roots []string, opts CompilerOptions) ([]RawDiagnostic, error) {
	var res struct{ Diagnostics []RawDiagnostic }
	err := s.call("check", map[string]any{"files": files, "roots": roots, "options": opts}, &res)
	return res.Diagnostics, err
}

// TypeAt returns the type at a UTF-16 offset of a file in the current
// snapshot (after Check).
func (s *Session) TypeAt(path string, utf16Offset int) (string, error) {
	var res struct{ Type string }
	err := s.call("typeAt", map[string]any{"path": path, "position": utf16Offset}, &res)
	return res.Type, err
}

// Transpile transpiles one module with TypeScript's transpileModule.
func (s *Session) Transpile(source, fileName string, opts CompilerOptions) (string, []RawDiagnostic, error) {
	var res struct {
		Output      string
		Diagnostics []RawDiagnostic
	}
	err := s.call("transpile", map[string]any{"source": source, "fileName": fileName, "options": opts}, &res)
	return res.Output, res.Diagnostics, err
}
