// Package adapters renders Garmi's AI content into each tool's native
// layout. Paths are the ones each tool documents (project.md section 12):
//
//	Claude Code: .claude/skills/<name>/SKILL.md, .claude/agents/<name>.md,
//	             .claude/rules/, CLAUDE.md (imports @AGENTS.md), .mcp.json
//	Cursor:      .cursor/skills/<name>/SKILL.md or the shared .agents/skills/,
//	             .cursor/agents/<name>.md, .cursor/rules/*.mdc, AGENTS.md,
//	             .cursor/mcp.json
//	Copilot:     .github/agents/<name>.agent.md, .github/skills/ (only when no
//	             .claude/skills or .agents/skills it discovers is written),
//	             .github/copilot-instructions.md, .vscode/mcp.json
//	Codex:       .agents/skills/<name>/SKILL.md, .codex/agents/<name>.toml,
//	             AGENTS.md, .codex/config.toml
package adapters

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/fessalonline/garmi/internal/ai/packs"
)

// Kind is how a fragment is merged into its file.
type Kind int

// Fragment kinds.
const (
	// File owns the whole file.
	File Kind = iota
	// MarkdownBlock owns the text between BlockBegin and BlockEnd in a
	// Markdown file; the rest of the file is the user's.
	MarkdownBlock
	// TOMLBlock owns the text between TOMLBegin and TOMLEnd in a TOML file.
	TOMLBlock
	// JSONKey owns one key of a JSON object file (Key is the path).
	JSONKey
	// Line requires a line in a file; when missing it is added in a
	// MarkdownBlock at the top of the file.
	Line
)

func (k Kind) String() string {
	return [...]string{"file", "markdown-block", "toml-block", "json-key", "line"}[k]
}

// Managed block markers.
const (
	BlockBegin = "<!-- garmi:ai:begin — managed by `garmi ai sync`; edit garmi-ai.yaml instead -->"
	BlockEnd   = "<!-- garmi:ai:end -->"
	TOMLBegin  = "# garmi:ai:begin — managed by `garmi ai sync`; edit garmi-ai.yaml instead"
	TOMLEnd    = "# garmi:ai:end"
)

// Fragment is a unit of managed content.
type Fragment struct {
	Target  string
	Path    string // slash-separated, relative to the workspace root
	Kind    Kind
	Key     []string // JSONKey only
	Content string   // text, or the JSON encoding of the value for JSONKey
}

// ID identifies the fragment's location (several targets may share one).
func (f Fragment) ID() string {
	if f.Kind == JSONKey {
		return f.Path + "#" + strings.Join(f.Key, ".")
	}
	return f.Path + "#" + f.Kind.String()
}

// MCPServer describes the garmi MCP server entry.
type MCPServer struct {
	Disabled  bool
	Transport string // stdio | http
	URL       string // http
	Command   string // stdio
	Args      []string
}

// Input is everything an adapter renders.
type Input struct {
	Targets       []string
	Skills        []packs.Skill
	Agents        []packs.Agent
	AgentsMd      bool     // write the managed AGENTS.md block
	Sources       []string // files to read first
	MCP           MCPServer
	MCPToolsNames []string
}

// Has reports whether a target is enabled.
func (in *Input) Has(t string) bool {
	for _, x := range in.Targets {
		if x == t {
			return true
		}
	}
	return false
}

// Adapter renders the fragments of one target.
type Adapter interface {
	Name() string
	Render(in *Input) []Fragment
}

// Get returns the adapter for a target.
func Get(name string) (Adapter, error) {
	switch name {
	case "claude":
		return Claude{}, nil
	case "cursor":
		return Cursor{}, nil
	case "copilot":
		return Copilot{}, nil
	case "codex":
		return Codex{}, nil
	}
	return nil, fmt.Errorf("unknown AI target %q", name)
}

// --- shared content ---------------------------------------------------------

func skillFiles(target, dir string, in *Input) []Fragment {
	var out []Fragment
	for _, s := range in.Skills {
		out = append(out, Fragment{Target: target, Path: dir + "/" + s.Name + "/SKILL.md", Kind: File, Content: string(s.Source)})
	}
	return out
}

// markdownAgent renders name/description frontmatter plus the prompt.
func markdownAgent(a packs.Agent) string {
	return fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n%s", a.Name, yamlString(a.Description), a.Prompt)
}

// yamlString quotes s as a YAML double-quoted scalar (JSON strings are valid).
func yamlString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// instructions is the shared instruction text for AGENTS.md and
// copilot-instructions.md.
func instructions(in *Input) string {
	var b strings.Builder
	b.WriteString("## Garmi\n\n")
	b.WriteString(packs.Rule("agents"))
	var read []string
	for _, s := range in.Sources {
		if s != "AGENTS.md" {
			read = append(read, "`"+s+"`")
		}
	}
	if len(read) > 0 {
		fmt.Fprintf(&b, "\nRead first: %s.\n", strings.Join(read, ", "))
	}
	if len(in.Skills) > 0 {
		b.WriteString("\nSkills: ")
		var names []string
		for _, s := range in.Skills {
			names = append(names, "`"+s.Name+"`")
		}
		b.WriteString(strings.Join(names, ", ") + ".\n")
	}
	if len(in.Agents) > 0 {
		b.WriteString("\nAgents: ")
		var names []string
		for _, a := range in.Agents {
			names = append(names, "`"+a.Name+"`")
		}
		b.WriteString(strings.Join(names, ", ") + ".\n")
	}
	if !in.MCP.Disabled {
		fmt.Fprintf(&b, "\nMCP server `garmi` (`garmi ai mcp`): %s. `task_runner` only runs tasks declared in a project's `project.yaml`.\n",
			"`"+strings.Join(in.MCPToolsNames, "`, `")+"`")
	}
	return b.String()
}

func agentsMdBlock(target string, in *Input) []Fragment {
	if !in.AgentsMd {
		return nil
	}
	return []Fragment{{Target: target, Path: "AGENTS.md", Kind: MarkdownBlock, Content: instructions(in)}}
}

func goxRule() string { return packs.Rule("gox") }

// jsonValue encodes v the way sync reads JSON keys back (2-space indent, no
// HTML escaping), so unchanged values compare equal.
func jsonValue(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return strings.TrimRight(b.String(), "\n")
}
