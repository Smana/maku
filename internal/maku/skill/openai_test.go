// SPDX-License-Identifier: Apache-2.0

package skill

import (
	"os"
	"path/filepath"
	"testing"

	"sigs.k8s.io/yaml"
)

// agents/openai.yaml is installed beside SKILL.md, parses as YAML, and declares the maku MCP server.
func TestOpenAIYAMLIsInstalledAndNamesMaku(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir, "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "maku-handoff", "agents", "openai.yaml"))
	if err != nil {
		t.Fatalf("agents/openai.yaml not installed: %v", err)
	}
	var cfg struct {
		Interface struct {
			DisplayName      string `json:"display_name"`
			ShortDescription string `json:"short_description"`
			DefaultPrompt    string `json:"default_prompt"`
		} `json:"interface"`
		Policy struct {
			AllowImplicitInvocation bool `json:"allow_implicit_invocation"`
		} `json:"policy"`
		Dependencies struct {
			Tools []struct {
				Type      string `json:"type"`
				Value     string `json:"value"`
				Transport string `json:"transport"`
			} `json:"tools"`
		} `json:"dependencies"`
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		t.Fatalf("parse agents/openai.yaml: %v", err)
	}
	if cfg.Interface.DisplayName != "Maku" || cfg.Interface.ShortDescription == "" || !cfg.Policy.AllowImplicitInvocation {
		t.Fatalf("unexpected interface/policy: %+v", cfg)
	}
	if len(cfg.Dependencies.Tools) != 1 || cfg.Dependencies.Tools[0].Type != "mcp" || cfg.Dependencies.Tools[0].Value != "maku" {
		t.Fatalf("unexpected dependencies: %+v", cfg.Dependencies.Tools)
	}
}
