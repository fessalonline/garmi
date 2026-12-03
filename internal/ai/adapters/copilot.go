package adapters

// Copilot renders GitHub Copilot files. Copilot discovers .claude/skills and
// .agents/skills, so .github/skills is written only when neither exists.
type Copilot struct{}

// Name implements Adapter.
func (Copilot) Name() string { return "copilot" }

// Render implements Adapter.
func (Copilot) Render(in *Input) []Fragment {
	var out []Fragment
	if !in.Has("claude") && !in.Has("codex") {
		out = skillFiles("copilot", ".github/skills", in)
	}
	for _, a := range in.Agents {
		out = append(out, Fragment{Target: "copilot", Path: ".github/agents/" + a.Name + ".agent.md", Kind: File, Content: markdownAgent(a)})
	}
	out = append(out, Fragment{Target: "copilot", Path: ".github/copilot-instructions.md", Kind: MarkdownBlock, Content: instructions(in)})
	if !in.MCP.Disabled {
		v := map[string]any{"type": "stdio", "command": in.MCP.Command, "args": in.MCP.Args}
		if in.MCP.Transport == "http" {
			v = map[string]any{"type": "http", "url": in.MCP.URL}
		}
		out = append(out, Fragment{Target: "copilot", Path: ".vscode/mcp.json", Kind: JSONKey, Key: []string{"servers", "garmi"}, Content: jsonValue(v)})
	}
	return out
}
