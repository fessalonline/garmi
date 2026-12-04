package mvc

import (
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"net/http"
	"strings"

	"github.com/fessalonline/garmi/pkg/routing"
)

// IslandsPrefix is the URL path the compiled islands (dist/wasm: <name>.wasm
// and wasm_exec.js) are served from.
const IslandsPrefix = "/_garmi/islands/"

// IslandVar is the template function that renders an island root:
//
//	{{ island "counter" .state }}
//
// It writes <garmi-island name="counter" id="counter-1">, stores state (as
// JSON) in window.__INITIAL_STATE__["counter-1"], and, on the first call in a
// response, loads wasm_exec.js and counter.wasm. A page may only use the
// island its `wasm` frontmatter names (per-route code splitting).
const IslandVar = "island"

// IslandFunc is the type of the island template function. An error stops the render.
type IslandFunc = func(name string, state any) (template.HTML, error)

// islandRenderer numbers island instances within one response.
type islandRenderer struct {
	page   *Page
	n      int
	loaded bool
}

func (ir *islandRenderer) render(name string, state any) (template.HTML, error) {
	want := ir.page.Doc.Frontmatter.WASM
	if name != want {
		if want == "" {
			return "", fmt.Errorf("island %q: page %s has no `wasm` frontmatter; add `wasm: %s`", name, ir.page.File, name)
		}
		return "", fmt.Errorf("island %q: page %s declares `wasm: %s`; a page ships only the island its frontmatter names", name, ir.page.File, want)
	}
	js, err := json.Marshal(state) // escapes <, > and & so the script cannot be closed early
	if err != nil {
		return "", fmt.Errorf("island %q: state is not JSON-serializable: %w", name, err)
	}
	ir.n++
	id := fmt.Sprintf("%s-%d", name, ir.n)
	idJS, _ := json.Marshal(id)
	var b strings.Builder
	fmt.Fprintf(&b, `<garmi-island name="%s" id="%s"></garmi-island>`, html.EscapeString(name), html.EscapeString(id))
	fmt.Fprintf(&b, `<script>(window.__INITIAL_STATE__=window.__INITIAL_STATE__||{})[%s]=%s;</script>`, idJS, js)
	if !ir.loaded {
		ir.loaded = true
		nameJS, _ := json.Marshal(name)
		fmt.Fprintf(&b, `<script src="%swasm_exec.js"></script>`, IslandsPrefix)
		fmt.Fprintf(&b, `<script>(()=>{const n=%s,go=new Go();WebAssembly.instantiateStreaming(fetch(%q+n+".wasm"),go.importObject)`+
			`.then(r=>go.run(r.instance)).catch(e=>console.error("garmi island "+n+":",e));})();</script>`, nameJS, IslandsPrefix)
	}
	return template.HTML(b.String()), nil
}

// withIslands adds the island declaration to the template globals.
func withIslands(globals map[string]any) map[string]any {
	out := make(map[string]any, len(globals)+1)
	for k, v := range globals {
		out[k] = v
	}
	if _, ok := out[IslandVar]; !ok {
		out[IslandVar] = (*IslandFunc)(nil)
	}
	return out
}

func registerIslands(r *routing.Router, islands fs.FS) error {
	if islands == nil {
		return nil
	}
	return r.Handle(http.MethodGet, IslandsPrefix+":file", http.StripPrefix(strings.TrimSuffix(IslandsPrefix, "/"), http.FileServerFS(islands)))
}
