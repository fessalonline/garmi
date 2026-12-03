package adapters

// Cursor renders Cursor files. Skills go to .cursor/skills, or to the shared
// .agents/skills (which Cursor also reads) when Codex is a target too, so
// each skill exists once.
type Cursor struct{}

// Name implements Adapter.
func (Cursor) Name() string { return "cursor" }

// Render implements Adapter.
func (Cursor) Render(in *Input) []Fragment {
	dir := ".cursor/skills"
	if in.Has("codex") {
		dir = ".agents/skills"
	}
	out := skillFiles("cursor", dir, in)
	for _, a := range in.Agents {
		out = append(out, Fragment{Target: "cursor", Path: ".cursor/agents/" + a.Name + ".md", Kind: File, Content: markdownAgent(a)})
	}
	out = append(out, Fragment{Target: "cursor", Path: ".cursor/rules/gox.mdc", Kind: File,
		Content: "---\ndescription: Garmi .gox page and layout rules\nglobs: \"**/*.gox\"\nalwaysApply: false\n---\n\n" + goxRule()})
	out = append(out, agentsMdBlock("cursor", in)...)
	if !in.AgentsMd {
		out = append(out, Fragment{Target: "cursor", Path: ".cursor/rules/garmi.mdc", Kind: File,
			Content: "---\ndescription: Garmi workspace rules\nalwaysApply: true\n---\n\n" + instructions(in)})
	}
	if !in.MCP.Disabled {
		v := map[string]any{"command": in.MCP.Command, "args": in.MCP.Args}
		if in.MCP.Transport == "http" {
			v = map[string]any{"url": in.MCP.URL}
		}
		out = append(out, Fragment{Target: "cursor", Path: ".cursor/mcp.json", Kind: JSONKey, Key: []string{"mcpServers", "garmi"}, Content: jsonValue(v)})
	}
	return out
}
