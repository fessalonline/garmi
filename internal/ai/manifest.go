// Package ai provisions AI coding tools for a Garmi workspace from the
// canonical manifest garmi-ai.yaml: skills, agents, rules and MCP
// configuration for Claude Code, Cursor, GitHub Copilot and Codex.
package ai

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/fessalonline/garmi/internal/ai/packs"
)

// ManifestFile is the canonical manifest's file name.
const ManifestFile = "garmi-ai.yaml"

// Targets are the supported AI tools.
var Targets = []string{"claude", "cursor", "copilot", "codex"}

// Manifest is garmi-ai.yaml.
type Manifest struct {
	Version int      `yaml:"version"`
	Targets []string `yaml:"targets"`
	Packs   []string `yaml:"packs"`
	Agents  []string `yaml:"agents"`
	MCP     MCP      `yaml:"mcp"`
	Rules   Rules    `yaml:"rules"`
}

// MCP configures the garmi MCP server entry written for each target.
type MCP struct {
	// Transport is stdio (default) or http.
	Transport string `yaml:"transport"`
	HTTP      struct {
		Addr string `yaml:"addr"`
	} `yaml:"http"`
	// Disabled skips writing MCP configuration.
	Disabled bool `yaml:"disabled,omitempty"`
}

// Rules configures instruction files.
type Rules struct {
	// AgentsMd is "managed-block" (default) to write a managed block into
	// AGENTS.md, or "off".
	AgentsMd string `yaml:"agentsMd"`
	// Sources are workspace files the generated instructions tell agents to
	// read first (e.g. AGENTS.md, project.md).
	Sources []string `yaml:"sources"`
}

// DefaultHTTPAddr is used when transport is http and no addr is set.
const DefaultHTTPAddr = "127.0.0.1:7777"

// DefaultManifest is what `garmi ai init` writes when there is no manifest.
func DefaultManifest(targets []string) *Manifest {
	return &Manifest{
		Version: 1,
		Targets: targets,
		Packs:   []string{packs.Core, packs.Backend, packs.Frontend, packs.DevOps},
		Agents:  packs.AgentNames(),
		MCP:     MCP{Transport: "stdio"},
		Rules:   Rules{AgentsMd: "managed-block", Sources: []string{"AGENTS.md"}},
	}
}

// LoadManifest reads and validates root/garmi-ai.yaml.
func LoadManifest(root string) (*Manifest, error) {
	b, err := os.ReadFile(filepath.Join(root, ManifestFile))
	if err != nil {
		return nil, err
	}
	var m Manifest
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	return &m, nil
}

// Validate checks every field and fills defaults.
func (m *Manifest) Validate() error {
	if m.Version != 1 {
		return fmt.Errorf("version must be 1, got %d", m.Version)
	}
	var errs []error
	if len(m.Targets) == 0 {
		errs = append(errs, fmt.Errorf("targets: at least one of %s", strings.Join(Targets, ", ")))
	}
	for _, t := range m.Targets {
		if !slices.Contains(Targets, t) {
			errs = append(errs, fmt.Errorf("targets: unknown target %q (supported: %s)", t, strings.Join(Targets, ", ")))
		}
	}
	for _, p := range m.Packs {
		if _, err := packs.Skills(p); err != nil {
			errs = append(errs, fmt.Errorf("packs: %w", err))
		}
	}
	for _, a := range m.Agents {
		if _, err := packs.LoadAgent(a); err != nil {
			errs = append(errs, fmt.Errorf("agents: %w", err))
		}
	}
	switch m.MCP.Transport {
	case "":
		m.MCP.Transport = "stdio"
	case "stdio", "http":
	default:
		errs = append(errs, fmt.Errorf("mcp.transport must be stdio or http, got %q", m.MCP.Transport))
	}
	if m.MCP.Transport == "http" && m.MCP.HTTP.Addr == "" {
		m.MCP.HTTP.Addr = DefaultHTTPAddr
	}
	switch m.Rules.AgentsMd {
	case "":
		m.Rules.AgentsMd = "managed-block"
	case "managed-block", "off":
	default:
		errs = append(errs, fmt.Errorf("rules.agentsMd must be managed-block or off, got %q", m.Rules.AgentsMd))
	}
	return errors.Join(errs...)
}

// Has reports whether target t is enabled.
func (m *Manifest) Has(t string) bool { return slices.Contains(m.Targets, t) }

// Save writes the manifest to root/garmi-ai.yaml.
func (m *Manifest) Save(root string) error {
	var b bytes.Buffer
	b.WriteString("# Canonical AI integration manifest. `garmi ai sync` renders it into each tool's\n# native layout; edit this file (or use `garmi ai add|remove`), not the generated files.\n")
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, ManifestFile), b.Bytes(), 0o644)
}
