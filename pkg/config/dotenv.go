package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
)

// ErrDotEnvSyntax is wrapped by DotEnv and ParseDotEnv errors for a malformed line.
var ErrDotEnvSyntax = errors.New("invalid .env line")

// DotEnv reads a .env file into a Map. A missing file is an empty Map, not
// an error, so production deployments that set real environment variables
// need no file. See ParseDotEnv for the format.
func DotEnv(path string) (Map, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Map{}, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseDotEnv(path, b)
}

// ParseDotEnv parses .env content: one KEY=VALUE per line, an optional
// leading "export ", blank lines and lines starting with '#' ignored, and
// values optionally wrapped in single or double quotes. Unquoted values end
// at " #". There is no variable interpolation. name is used in error
// messages.
func ParseDotEnv(name string, content []byte) (Map, error) {
	m := Map{}
	sc := bufio.NewScanner(bytes.NewReader(content))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || !validKey(key) {
			return nil, fmt.Errorf("%s:%d: %w: want KEY=VALUE", name, n, ErrDotEnvSyntax)
		}
		val = strings.TrimSpace(val)
		switch {
		case len(val) >= 1 && (val[0] == '"' || val[0] == '\''):
			end := strings.IndexByte(val[1:], val[0])
			if end < 0 {
				return nil, fmt.Errorf("%s:%d: %w: unterminated quote", name, n, ErrDotEnvSyntax)
			}
			if rest := strings.TrimSpace(val[end+2:]); rest != "" && !strings.HasPrefix(rest, "#") {
				return nil, fmt.Errorf("%s:%d: %w: text after closing quote", name, n, ErrDotEnvSyntax)
			}
			val = val[1 : end+1]
		default:
			if i := strings.Index(val, " #"); i >= 0 {
				val = strings.TrimSpace(val[:i])
			}
		}
		m[key] = val
	}
	return m, sc.Err()
}

func validKey(k string) bool {
	if k == "" {
		return false
	}
	for i, r := range k {
		ok := r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (i > 0 && r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}
