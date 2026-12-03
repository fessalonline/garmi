package workspace

import (
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Match reports whether the slash-separated relative path name matches the
// glob pattern. Patterns use path.Match syntax per segment, plus "**" which
// matches zero or more whole segments. A pattern ending in "/" matches
// everything below that directory.
func Match(pattern, name string) bool {
	pattern = strings.TrimPrefix(pattern, "./")
	if strings.HasSuffix(pattern, "/") {
		pattern += "**"
	}
	return matchSegs(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchSegs(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			rest := pat[1:]
			for i := 0; i <= len(name); i++ {
				if matchSegs(rest, name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		ok, err := path.Match(pat[0], name[0])
		if err != nil || !ok {
			return false
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0
}

// skipDir reports directories never walked for inputs or discovery.
func skipDir(name string) bool {
	return name == "node_modules" || name == "vendor" ||
		(strings.HasPrefix(name, ".") && name != ".") || strings.HasPrefix(name, "_")
}

// Glob returns the files under root (slash-separated, relative to root)
// matching any of the patterns, sorted. Patterns prefixed with "!" exclude.
// Hidden directories, node_modules and vendor are not walked.
func Glob(root string, patterns []string) ([]string, error) {
	var include, exclude []string
	for _, p := range patterns {
		if e, ok := strings.CutPrefix(p, "!"); ok {
			exclude = append(exclude, e)
		} else {
			include = append(include, p)
		}
	}
	if len(include) == 0 {
		return nil, nil
	}
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if matchAny(include, rel) && !matchAny(exclude, rel) {
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

func matchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if Match(p, name) {
			return true
		}
	}
	return false
}
