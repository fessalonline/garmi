// Package packs embeds Garmi's AI skill packs, agent definitions and rules.
//
// Layout: <pack>/<skill>/SKILL.md, agents/<agent>.md, rules/<rule>.md. Skills
// and agents are Markdown with YAML frontmatter (name, description), the
// format Claude Code, Cursor, Copilot and Codex all read for skills.
package packs

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed all:garmi-core all:garmi-backend all:garmi-frontend all:garmi-devops all:garmi-ts-templates agents rules
var files embed.FS

// Skill is one skill of a pack.
type Skill struct {
	Pack        string
	Name        string
	Description string
	Body        string // after the frontmatter
	Source      []byte // the whole SKILL.md
}

// Agent is a pre-built agent definition.
type Agent struct {
	Name        string
	Description string
	Prompt      string // the system prompt (body)
}

// Pack names.
const (
	Core        = "garmi-core"
	Backend     = "garmi-backend"
	Frontend    = "garmi-frontend"
	DevOps      = "garmi-devops"
	TSTemplates = "garmi-ts-templates"
	Mobile      = "garmi-mobile"
)

// Names lists the packs that can be installed.
func Names() []string { return []string{Core, Backend, Frontend, DevOps, TSTemplates} }

// ErrUnknownPack is returned for a pack that does not exist.
var ErrUnknownPack = errors.New("unknown pack")

// Skills returns the skills of a pack, sorted by name.
func Skills(pack string) ([]Skill, error) {
	if pack == Mobile {
		return nil, fmt.Errorf("%w %q: the mobile pack arrives with mobile support in Phase 4", ErrUnknownPack, pack)
	}
	ents, err := fs.ReadDir(files, pack)
	if err != nil || pack == "agents" || pack == "rules" {
		return nil, fmt.Errorf("%w %q (available: %s)", ErrUnknownPack, pack, strings.Join(Names(), ", "))
	}
	var out []Skill
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		src, err := files.ReadFile(path.Join(pack, e.Name(), "SKILL.md"))
		if err != nil {
			return nil, err
		}
		fm, body, err := ParseFrontmatter(src)
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", pack, e.Name(), err)
		}
		if err := ValidateSkill(e.Name(), fm); err != nil {
			return nil, fmt.Errorf("%s/%s: %w", pack, e.Name(), err)
		}
		out = append(out, Skill{Pack: pack, Name: fm.Name, Description: fm.Description, Body: body, Source: src})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// AgentNames lists the pre-built agents.
func AgentNames() []string {
	ents, _ := fs.ReadDir(files, "agents")
	var out []string
	for _, e := range ents {
		out = append(out, strings.TrimSuffix(e.Name(), ".md"))
	}
	return out
}

// LoadAgent returns a pre-built agent.
func LoadAgent(name string) (Agent, error) {
	src, err := files.ReadFile("agents/" + name + ".md")
	if err != nil {
		return Agent{}, fmt.Errorf("unknown agent %q (available: %s)", name, strings.Join(AgentNames(), ", "))
	}
	fm, body, err := ParseFrontmatter(src)
	if err != nil {
		return Agent{}, fmt.Errorf("agents/%s: %w", name, err)
	}
	if err := ValidateSkill(name, fm); err != nil {
		return Agent{}, fmt.Errorf("agents/%s: %w", name, err)
	}
	return Agent{Name: fm.Name, Description: fm.Description, Prompt: body}, nil
}

// Rule returns a rules file body (rules/<name>.md).
func Rule(name string) string {
	b, err := files.ReadFile("rules/" + name + ".md")
	if err != nil {
		panic(err) // embedded; a missing rule is a build bug
	}
	return string(b)
}

// Frontmatter is the YAML header of a SKILL.md or agent file.
type Frontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// ParseFrontmatter splits "---\nyaml\n---\nbody". Unknown keys are allowed
// (tools add their own, e.g. allowed-tools).
func ParseFrontmatter(src []byte) (Frontmatter, string, error) {
	var fm Frontmatter
	s := string(bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n")))
	if !strings.HasPrefix(s, "---\n") {
		return fm, "", errors.New("missing YAML frontmatter (the file must start with ---)")
	}
	end := strings.Index(s[4:], "\n---\n")
	if end < 0 {
		return fm, "", errors.New("unterminated YAML frontmatter")
	}
	if err := yaml.Unmarshal([]byte(s[4:4+end]), &fm); err != nil {
		return fm, "", fmt.Errorf("invalid YAML frontmatter: %w", err)
	}
	return fm, strings.TrimLeft(s[4+end+5:], "\n"), nil
}

var nameRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidateSkill checks the frontmatter rules shared by the four targets:
// name is lowercase-hyphenated, at most 64 characters and equal to its
// directory (or file) name; description is present and at most 1024
// characters.
func ValidateSkill(dirName string, fm Frontmatter) error {
	switch {
	case fm.Name == "":
		return errors.New("frontmatter: name is required")
	case !nameRe.MatchString(fm.Name) || len(fm.Name) > 64:
		return fmt.Errorf("frontmatter: name %q must be lowercase letters, digits and single hyphens, at most 64 characters", fm.Name)
	case fm.Name != dirName:
		return fmt.Errorf("frontmatter: name %q must match its directory or file name %q", fm.Name, dirName)
	case strings.TrimSpace(fm.Description) == "":
		return errors.New("frontmatter: description is required")
	case len(fm.Description) > 1024:
		return fmt.Errorf("frontmatter: description is %d characters; at most 1024", len(fm.Description))
	}
	return nil
}
