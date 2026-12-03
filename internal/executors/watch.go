package executors

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/fessalonline/garmi/internal/workspace"
)

// Fingerprint summarizes paths, sizes and modification times of files under
// dirs that match patterns. It is cheap enough to poll.
func Fingerprint(dirs []string, patterns []string) (string, error) {
	h := sha256.New()
	for _, d := range dirs {
		files, err := workspace.Glob(d, patterns)
		if err != nil {
			return "", err
		}
		for _, f := range files {
			info, err := os.Stat(filepath.Join(d, filepath.FromSlash(f)))
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				return "", err
			}
			fmt.Fprintf(h, "%s/%s|%d|%d\n", d, f, info.Size(), info.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Watch calls fn once, then again every time the fingerprint of dirs changes,
// polling every interval until ctx is cancelled.
func Watch(ctx context.Context, dirs, patterns []string, interval time.Duration, fn func(context.Context) error) error {
	last, err := Fingerprint(dirs, patterns)
	if err != nil {
		return err
	}
	if err := fn(ctx); err != nil && ctx.Err() == nil {
		// Task failures are reported by fn; keep watching.
		_ = err
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			fp, err := Fingerprint(dirs, patterns)
			if err != nil && !isNotExist(err) {
				return err
			}
			if fp != last {
				last = fp
				_ = fn(ctx)
			}
		}
	}
}

func isNotExist(err error) bool { return err != nil && (os.IsNotExist(err) || err == fs.ErrNotExist) }
