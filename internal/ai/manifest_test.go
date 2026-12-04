package ai

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fessalonline/garmi/internal/testkit/assert"
	"github.com/fessalonline/garmi/internal/testkit/require"
)

// The golden files are yaml.v3's output for the same manifests, captured before pkg/yaml
// replaced it (ADR 0009 step 4), so Save writes the same bytes as before.
func TestManifestSaveMatchesGolden(t *testing.T) {
	full := DefaultManifest([]string{"claude", "cursor"})
	full.MCP = MCP{Transport: "http", Disabled: true}
	full.MCP.HTTP.Addr = "127.0.0.1:7777"
	full.Packs = nil
	full.Rules.Sources = []string{"AGENTS.md", "project.md", "it's: here", "true", "", "#x"}
	tests := []struct {
		golden string
		m      *Manifest
	}{
		{"manifest_default.golden", DefaultManifest([]string{"claude", "cursor"})},
		{"manifest_full.golden", full},
	}
	for _, tt := range tests {
		t.Run(tt.golden, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, tt.m.Save(dir))
			got, err := os.ReadFile(filepath.Join(dir, ManifestFile))
			require.NoError(t, err)
			want, err := os.ReadFile(filepath.Join("testdata", tt.golden))
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got))

			// It reads back to the same manifest (Packs: nil reads back as []).
			back, err := LoadManifest(dir)
			require.NoError(t, err)
			if tt.m.Packs == nil {
				tt.m.Packs = []string{}
			}
			assert.Equal(t, tt.m, back)
		})
	}
}

func TestLoadManifestRejectsUnknownKeys(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ManifestFile), []byte("version: 1\ntargets: [claude]\ntarget: [x]\n"), 0o644))
	_, err := LoadManifest(dir)
	assert.ErrorContains(t, err, `garmi-ai.yaml: line 3, column 1: unknown field "target"`)
}
