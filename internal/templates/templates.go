// Package templates embeds the generator templates. Templates use [[ ]]
// delimiters so that .gox {{ }} blocks pass through untouched.
package templates

import (
	"bytes"
	"embed"
	"fmt"
	"strings"
	"text/template"
)

//go:embed all:files
var FS embed.FS

var funcs = template.FuncMap{
	"join":  strings.Join,
	"lower": strings.ToLower,
	"quote": func(s string) string { return fmt.Sprintf("%q", s) },
}

// Render executes files/<name>.tmpl with data.
func Render(name string, data any) ([]byte, error) {
	src, err := FS.ReadFile("files/" + name + ".tmpl")
	if err != nil {
		return nil, fmt.Errorf("template %s: %w", name, err)
	}
	t, err := template.New(name).Delims("[[", "]]").Funcs(funcs).Option("missingkey=error").Parse(string(src))
	if err != nil {
		return nil, fmt.Errorf("template %s: %w", name, err)
	}
	var b bytes.Buffer
	if err := t.Execute(&b, data); err != nil {
		return nil, fmt.Errorf("template %s: %w", name, err)
	}
	return b.Bytes(), nil
}

// Names lists every embedded template (without the .tmpl suffix).
func Names() ([]string, error) {
	var out []string
	err := walk("files", func(p string) {
		out = append(out, strings.TrimSuffix(strings.TrimPrefix(p, "files/"), ".tmpl"))
	})
	return out, err
}

func walk(dir string, fn func(string)) error {
	ents, err := FS.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		p := dir + "/" + e.Name()
		if e.IsDir() {
			if err := walk(p, fn); err != nil {
				return err
			}
			continue
		}
		fn(p)
	}
	return nil
}
