package adapters

// Claude renders Claude Code files.
type Claude struct{}

// Name implements Adapter.
func (Claude) Name() string { return "claude" }

// Render implements Adapter.
func (Claude) Render(in *Input) []Fragment {
	out := skillFiles("claude", ".claude/skills", in)
	for _, a := range in.Agents {
		out = append(out, Fragment{Target: "claude", Path: ".claude/agents/" + a.Name + ".md", Kind: File, Content: markdownAgent(a)})
	}
	out = append(out, Fragment{Target: "claude", Path: ".claude/rules/gox.md", Kind: File,
		Content: "---\npaths:\n  - \"**/*.gox\"\n---\n\n" + goxRule()})
	if in.AgentsMd {
		out = append(out, agentsMdBlock("claude", in)...)
		out = append(out, Fragment{Target: "claude", Path: "CLAUDE.md", Kind: Line, Content: "@AGENTS.md"})
	} else {
		out = append(out, Fragment{Target: "claude", Path: ".claude/rules/garmi.md", Kind: File, Content: instructions(in)})
	}
	if !in.MCP.Disabled {
		v := map[string]any{"command": in.MCP.Command, "args": in.MCP.Args}
		if in.MCP.Transport == "http" {
			v = map[string]any{"type": "http", "url": in.MCP.URL}
		}
		out = append(out, Fragment{Target: "claude", Path: ".mcp.json", Kind: JSONKey, Key: []string{"mcpServers", "garmi"}, Content: jsonValue(v)})
	}
	return out
}
