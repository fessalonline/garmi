package adapters

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/fessalonline/garmi/internal/ai/packs"
)

// Codex renders OpenAI Codex files.
type Codex struct{}

// Name implements Adapter.
func (Codex) Name() string { return "codex" }

// Render implements Adapter.
func (Codex) Render(in *Input) []Fragment {
	out := skillFiles("codex", ".agents/skills", in)
	for _, a := range in.Agents {
		out = append(out, Fragment{Target: "codex", Path: ".codex/agents/" + a.Name + ".toml", Kind: File, Content: tomlAgent(a)})
	}
	out = append(out, agentsMdBlock("codex", in)...)
	if !in.MCP.Disabled {
		var b strings.Builder
		b.WriteString("[mcp_servers.garmi]\n")
		if in.MCP.Transport == "http" {
			fmt.Fprintf(&b, "url = %s\n", strconv.Quote(in.MCP.URL))
		} else {
			fmt.Fprintf(&b, "command = %s\n", strconv.Quote(in.MCP.Command))
			var args []string
			for _, a := range in.MCP.Args {
				args = append(args, strconv.Quote(a))
			}
			fmt.Fprintf(&b, "args = [%s]\n", strings.Join(args, ", "))
		}
		out = append(out, Fragment{Target: "codex", Path: ".codex/config.toml", Kind: TOMLBlock, Content: b.String()})
	}
	return out
}

// tomlAgent renders a Codex custom agent.
func tomlAgent(a packs.Agent) string {
	prompt := strings.ReplaceAll(a.Prompt, `\`, `\\`)
	prompt = strings.ReplaceAll(prompt, `"""`, `\"\"\"`)
	return fmt.Sprintf("# Managed by `garmi ai sync`; edit garmi-ai.yaml instead.\nname = %s\ndescription = %s\ndeveloper_instructions = \"\"\"\n%s\"\"\"\n",
		strconv.Quote(a.Name), strconv.Quote(a.Description), prompt)
}
