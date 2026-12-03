package scheduler

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"sync"
)

// LongRunning is implemented by executors whose tasks do not finish on their
// own (dev servers). Their output is streamed line by line, prefixed with the
// task ID in a per-project color, instead of being buffered until the end;
// they are never cached.
type LongRunning interface {
	LongRunning() bool
}

func isLongRunning(e Executor) bool {
	lr, ok := e.(LongRunning)
	return ok && lr.LongRunning()
}

var palette = []string{"36", "35", "33", "32", "34", "96", "95", "93", "92", "94"}

// Color returns the ANSI color code assigned to a name.
func Color(name string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	return palette[h.Sum32()%uint32(len(palette))]
}

// UseColor reports whether output to w should be colored.
func UseColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// PrefixWriter writes complete lines to Out, each prefixed with Prefix
// (colored with Color when Colored). It is safe for concurrent use, and
// writers sharing Mu never interleave within a line.
type PrefixWriter struct {
	Out     io.Writer
	Mu      *sync.Mutex
	Prefix  string
	Color   string
	Colored bool
	buf     bytes.Buffer
}

func (w *PrefixWriter) Write(p []byte) (int, error) {
	w.Mu.Lock()
	defer w.Mu.Unlock()
	w.buf.Write(p)
	for {
		line, err := w.buf.ReadBytes('\n')
		if err != nil {
			w.buf.Write(line) // incomplete line: keep for the next write
			return len(p), nil
		}
		w.writeLine(line)
	}
}

func (w *PrefixWriter) writeLine(line []byte) {
	if w.Colored {
		fmt.Fprintf(w.Out, "\x1b[%sm%s │\x1b[0m %s", w.Color, w.Prefix, line)
	} else {
		fmt.Fprintf(w.Out, "%s │ %s", w.Prefix, line)
	}
}

// Flush writes a trailing incomplete line.
func (w *PrefixWriter) Flush() {
	w.Mu.Lock()
	defer w.Mu.Unlock()
	if w.buf.Len() > 0 {
		w.writeLine(append(w.buf.Bytes(), '\n'))
		w.buf.Reset()
	}
}

// Sub returns a writer for a child process of this task, e.g. "web:app".
func (w *PrefixWriter) Sub(name string) *PrefixWriter {
	return &PrefixWriter{Out: w.Out, Mu: w.Mu, Prefix: w.Prefix + ":" + name, Color: w.Color, Colored: w.Colored}
}
