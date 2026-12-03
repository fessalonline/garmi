package ai

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strings"

	"github.com/fessalonline/garmi/internal/ai/packs"
)

// Severity of a doctor finding.
type Severity string

// Severities.
const (
	SevError   Severity = "error"
	SevWarning Severity = "warning"
	SevInfo    Severity = "info"
)

// Finding is one doctor result.
type Finding struct {
	Severity Severity
	Target   string
	Message  string
}

func (f Finding) String() string {
	t := ""
	if f.Target != "" {
		t = "[" + f.Target + "] "
	}
	return fmt.Sprintf("%-7s %s%s", f.Severity, t, f.Message)
}

// DoctorLookPath is exec.LookPath, replaceable in tests.
var DoctorLookPath = exec.LookPath

var skillDirs = map[string][]string{
	"claude":  {".claude/skills"},
	"cursor":  {".cursor/skills", ".agents/skills"},
	"copilot": {".github/skills", ".claude/skills", ".agents/skills"},
	"codex":   {".agents/skills"},
}

var mcpConfig = map[string]string{
	"claude":  ".mcp.json",
	"cursor":  ".cursor/mcp.json",
	"copilot": ".vscode/mcp.json",
	"codex":   ".codex/config.toml",
}

var toolBinary = map[string]string{"claude": "claude", "cursor": "cursor", "copilot": "gh", "codex": "codex"}

// Doctor validates the AI setup of a workspace: the manifest, the
// frontmatter of every skill and agent file the targets read, MCP
// configuration (a missing entry is a warning), drift, and tool binaries.
func Doctor(root string) []Finding {
	var out []Finding
	add := func(s Severity, target, format string, a ...any) {
		out = append(out, Finding{Severity: s, Target: target, Message: fmt.Sprintf(format, a...)})
	}
	m, err := LoadManifest(root)
	if err != nil {
		add(SevError, "", "%v", err)
		return out
	}
	add(SevInfo, "", "manifest ok: targets %s; packs %s; %d agent(s)", strings.Join(m.Targets, ", "), strings.Join(m.Packs, ", "), len(m.Agents))

	checked := map[string]bool{}
	for _, t := range m.Targets {
		n := 0
		for _, dir := range skillDirs[t] {
			ents, err := os.ReadDir(abs(root, dir))
			if err != nil {
				continue
			}
			for _, e := range ents {
				if !e.IsDir() {
					continue
				}
				rel := path.Join(dir, e.Name(), "SKILL.md")
				n++
				if checked[rel] {
					continue
				}
				checked[rel] = true
				if msg := checkMarkdownFile(root, rel, e.Name()); msg != "" {
					add(SevError, t, "%s: %s", rel, msg)
				}
			}
		}
		if n == 0 && len(m.Packs) > 0 {
			add(SevWarning, t, "no skills found in %s; run `garmi ai sync`", strings.Join(skillDirs[t], " or "))
		}
		for _, a := range m.Agents {
			switch t {
			case "claude":
				out = append(out, agentFinding(root, t, ".claude/agents/"+a+".md", a)...)
			case "cursor":
				out = append(out, agentFinding(root, t, ".cursor/agents/"+a+".md", a)...)
			case "copilot":
				out = append(out, agentFinding(root, t, ".github/agents/"+a+".agent.md", a)...)
			case "codex":
				out = append(out, codexAgentFinding(root, ".codex/agents/"+a+".toml", a)...)
			}
		}
		if !m.MCP.Disabled {
			out = append(out, mcpFinding(root, t)...)
		}
		if bin := toolBinary[t]; bin != "" {
			if _, err := DoctorLookPath(bin); err != nil {
				add(SevInfo, t, "%s CLI not found on PATH (optional)", bin)
			}
		}
	}
	if m.Has("claude") && m.Rules.AgentsMd != "off" {
		if text, ok, _ := readOptional(abs(root, "CLAUDE.md")); !ok || !hasLine(text, "@AGENTS.md") {
			add(SevWarning, "claude", "CLAUDE.md does not import @AGENTS.md; run `garmi ai sync`")
		}
	}
	if !m.MCP.Disabled && m.MCP.Transport == "stdio" {
		if _, err := DoctorLookPath("garmi"); err != nil {
			add(SevWarning, "", "the MCP configuration runs `garmi ai mcp`, but garmi is not on PATH")
		}
	}
	if r, err := Check(root, m); err != nil {
		add(SevError, "", "drift check: %v", err)
	} else if d := r.Drift(); len(d) > 0 {
		add(SevWarning, "", "%d managed file(s) differ from garmi-ai.yaml (first: %s, %s); run `garmi ai sync`", len(d), d[0].Path, d[0].State)
	}
	return out
}

func checkMarkdownFile(root, rel, name string) string {
	b, err := os.ReadFile(abs(root, rel))
	if err != nil {
		return err.Error()
	}
	fm, _, err := packs.ParseFrontmatter(b)
	if err != nil {
		return err.Error()
	}
	if err := packs.ValidateSkill(name, fm); err != nil {
		return err.Error()
	}
	return ""
}

func agentFinding(root, target, rel, name string) []Finding {
	if _, err := os.Stat(abs(root, rel)); err != nil {
		return []Finding{{SevWarning, target, rel + ": missing; run `garmi ai sync`"}}
	}
	if msg := checkMarkdownFile(root, rel, name); msg != "" {
		return []Finding{{SevError, target, rel + ": " + msg}}
	}
	return nil
}

// codexAgentFinding checks the required keys of a Codex agent file.
func codexAgentFinding(root, rel, name string) []Finding {
	f, err := os.Open(abs(root, rel))
	if err != nil {
		return []Finding{{SevWarning, "codex", rel + ": missing; run `garmi ai sync`"}}
	}
	defer f.Close()
	keys := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), "="); ok && !strings.HasPrefix(strings.TrimSpace(k), "#") {
			keys[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	var out []Finding
	for _, k := range []string{"name", "description", "developer_instructions"} {
		if keys[k] == "" {
			out = append(out, Finding{SevError, "codex", fmt.Sprintf("%s: %s is required", rel, k)})
		}
	}
	if keys["name"] != "" && strings.Trim(keys["name"], `"`) != name {
		out = append(out, Finding{SevError, "codex", fmt.Sprintf("%s: name %s must be %q", rel, keys["name"], name)})
	}
	return out
}

func mcpFinding(root, target string) []Finding {
	rel := mcpConfig[target]
	text, ok, err := readOptional(abs(root, rel))
	if err != nil {
		return []Finding{{SevError, target, rel + ": " + err.Error()}}
	}
	missing := Finding{SevWarning, target, fmt.Sprintf("MCP config missing: %s has no garmi server; run `garmi ai sync`", rel)}
	if !ok {
		return []Finding{missing}
	}
	if strings.HasSuffix(rel, ".toml") {
		if !strings.Contains(text, "[mcp_servers.garmi]") {
			return []Finding{missing}
		}
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(text), &obj); err != nil {
		return []Finding{{SevError, target, fmt.Sprintf("%s: invalid JSON: %v", rel, err)}}
	}
	key := []string{"mcpServers", "garmi"}
	if target == "copilot" {
		key = []string{"servers", "garmi"}
	}
	if _, ok := getKey(obj, key); !ok {
		return []Finding{missing}
	}
	return nil
}

func hasLine(text, line string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) == line {
			return true
		}
	}
	return false
}

// Status summarizes the AI setup for `garmi ai status`.
type Status struct {
	Manifest *Manifest
	Files    map[string]int // target -> managed fragments
	Report   *Report
}

// GetStatus computes the status of a workspace.
func GetStatus(root string) (*Status, error) {
	m, err := LoadManifest(root)
	if err != nil {
		return nil, err
	}
	frags, err := Render(m)
	if err != nil {
		return nil, err
	}
	st := &Status{Manifest: m, Files: map[string]int{}}
	for _, f := range frags {
		st.Files[f.Target]++
	}
	if st.Report, err = Check(root, m); err != nil {
		return nil, err
	}
	return st, nil
}
