package main

import (
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// canonicalSkillFrontmatter parses the YAML frontmatter of .claude/skills/trvl.md.
func canonicalSkillFrontmatter(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile("../../.claude/skills/trvl.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		t.Fatal("skill does not start with a frontmatter fence")
	}
	block, _, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		t.Fatal("skill frontmatter is not closed")
	}
	var fm map[string]any
	if err := yaml.Unmarshal([]byte(block), &fm); err != nil {
		t.Fatalf("frontmatter is not valid YAML: %v", err)
	}
	return fm
}

// The Agent Skills specification defines allowed-tools as one space-separated
// string, and Claude Code accepts that form for a local skill too. The tool names
// and patterns are the ones the skill always had; only the YAML shape changed.
func TestCanonicalSkillAllowedToolsIsOneString(t *testing.T) {
	fm := canonicalSkillFrontmatter(t)
	got, ok := fm["allowed-tools"].(string)
	if !ok {
		t.Fatalf("allowed-tools is %T, want one space-separated string", fm["allowed-tools"])
	}
	const want = "Bash mcp__gateway__gateway_invoke mcp__gateway__gateway_search_tools"
	if got != want {
		t.Errorf("allowed-tools = %q, want %q", got, want)
	}
	if fm["name"] != "trvl" {
		t.Errorf("name = %v, want trvl", fm["name"])
	}
}
