package tsmap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LSP is a minimal client of the native compiler's language server
// (`tsc --lsp --stdio`), used for hover types. It speaks standard LSP over
// stdin/stdout with Content-Length framing.
type LSP struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	out    *bufio.Reader
	mu     sync.Mutex
	next   int
	opened map[string]int // URI -> version
	stderr strings.Builder
}

// StartLSP starts the language server for the project at dir. tsc is the
// command that runs the compiler.
func StartLSP(ctx context.Context, tsc []string, dir string) (*LSP, error) {
	args := append(append([]string{}, tsc[1:]...), "--lsp", "--stdio")
	cmd := exec.CommandContext(ctx, tsc[0], args...)
	cmd.Dir = dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	l := &LSP{cmd: cmd, stdin: stdin, out: bufio.NewReader(stdout), opened: map[string]int{}}
	cmd.Stderr = &lockedBuilder{b: &l.stderr}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	init := map[string]any{
		"processId":        os.Getpid(),
		"rootUri":          fileURI(dir),
		"capabilities":     map[string]any{"textDocument": map[string]any{"hover": map[string]any{"contentFormat": []string{"markdown", "plaintext"}}}},
		"workspaceFolders": []map[string]any{{"uri": fileURI(dir), "name": filepath.Base(dir)}},
	}
	if err := l.call("initialize", init, nil); err != nil {
		_ = l.Close()
		return nil, err
	}
	if err := l.notify("initialized", map[string]any{}); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

type lockedBuilder struct {
	mu sync.Mutex
	b  *strings.Builder
}

func (w *lockedBuilder) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

// Hover returns the hover text at a 0-based line and UTF-16 character of
// the file at path (absolute), opening or refreshing it from disk first.
// It returns "" when there is nothing at that position.
func (l *LSP) Hover(path string, line, character int) (string, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	uri := fileURI(path)
	l.mu.Lock()
	v, open := l.opened[uri]
	l.opened[uri] = v + 1
	l.mu.Unlock()
	if !open {
		err = l.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
			"uri": uri, "languageId": "typescript", "version": 1, "text": string(src)}})
	} else {
		err = l.notify("textDocument/didChange", map[string]any{
			"textDocument":   map[string]any{"uri": uri, "version": v + 1},
			"contentChanges": []map[string]any{{"text": string(src)}},
		})
	}
	if err != nil {
		return "", err
	}
	var res *struct {
		Contents json.RawMessage `json:"contents"`
	}
	if err := l.call("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     map[string]any{"line": line, "character": character},
	}, &res); err != nil {
		return "", err
	}
	if res == nil {
		return "", nil
	}
	return hoverText(res.Contents), nil
}

// hoverText extracts the code of a hover result: MarkupContent, a
// MarkedString or an array of them.
func hoverText(raw json.RawMessage) string {
	var markup struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &markup) == nil && markup.Value != "" {
		return firstCodeBlock(markup.Value)
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return firstCodeBlock(s)
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
		var ms struct {
			Value string `json:"value"`
		}
		if json.Unmarshal(list[0], &ms) == nil && ms.Value != "" {
			return strings.TrimSpace(ms.Value)
		}
		if json.Unmarshal(list[0], &s) == nil {
			return firstCodeBlock(s)
		}
	}
	return ""
}

// firstCodeBlock returns the content of the first ``` block of markdown,
// or the text itself.
func firstCodeBlock(md string) string {
	start := strings.Index(md, "```")
	if start < 0 {
		return strings.TrimSpace(md)
	}
	rest := md[start+3:]
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[nl+1:]
	}
	if end := strings.Index(rest, "```"); end >= 0 {
		rest = rest[:end]
	}
	return strings.TrimSpace(rest)
}

// Close shuts the server down.
func (l *LSP) Close() error {
	done := make(chan struct{})
	go func() {
		_ = l.call("shutdown", nil, nil)
		_ = l.notify("exit", nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
	_ = l.stdin.Close()
	if l.cmd.Process != nil {
		_ = l.cmd.Process.Kill()
	}
	_ = l.cmd.Wait()
	return nil
}

func (l *LSP) notify(method string, params any) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

// call sends a request and reads messages until its response, answering
// server requests with null and skipping notifications.
func (l *LSP) call(method string, params, result any) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.next++
	id := l.next
	if err := l.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		msg, err := l.read()
		if err != nil {
			return fmt.Errorf("TypeScript language server: %w%s", err, l.stderrTail())
		}
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(msg, &m); err != nil {
			return fmt.Errorf("TypeScript language server: bad message: %w", err)
		}
		switch {
		case m.Method != "" && len(m.ID) > 0:
			// A request from the server (configuration, registration):
			// answer null.
			if err := l.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": nil}); err != nil {
				return err
			}
		case m.Method != "":
			// A notification (diagnostics, logs): not needed.
		case string(m.ID) == strconv.Itoa(id):
			if m.Error != nil {
				return fmt.Errorf("TypeScript language server: %s: %s", method, m.Error.Message)
			}
			if result != nil && len(m.Result) > 0 {
				return json.Unmarshal(m.Result, result)
			}
			return nil
		}
	}
}

func (l *LSP) write(msg any) error {
	b, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(l.stdin, "Content-Length: %d\r\n\r\n", len(b)); err != nil {
		return fmt.Errorf("TypeScript language server is not running: %w%s", err, l.stderrTail())
	}
	_, err = l.stdin.Write(b)
	return err
}

func (l *LSP) read() ([]byte, error) {
	n := -1
	for {
		line, err := l.out.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if v, ok := strings.CutPrefix(line, "Content-Length:"); ok {
			if n, err = strconv.Atoi(strings.TrimSpace(v)); err != nil {
				return nil, fmt.Errorf("bad Content-Length %q", v)
			}
		}
	}
	if n < 0 {
		return nil, errors.New("message without Content-Length")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(l.out, b)
	return b, err
}

func (l *LSP) stderrTail() string {
	s := strings.TrimSpace(l.stderr.String())
	if s == "" {
		return ""
	}
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return ": " + s
}

func fileURI(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = p
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String()
}

// LSPPosition converts a byte offset in src to an LSP position: a 0-based
// line and a UTF-16 character within it.
func LSPPosition(src string, off int) (line, character int) {
	if off > len(src) {
		off = len(src)
	}
	start := strings.LastIndexByte(src[:off], '\n') + 1
	return strings.Count(src[:off], "\n"), UTF16Offset(src, off) - UTF16Offset(src, start)
}
