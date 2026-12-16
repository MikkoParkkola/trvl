package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl"
)

func installSkillPath(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(home, ".claude", "skills", "trvl", "SKILL.md")
}

func writeInstallFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readInstallFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// preexistingConfig writes a Claude Code config that already holds a trvl entry.
func preexistingConfig(t *testing.T) string {
	t.Helper()
	path := installConfigPath(t, "claude-code")
	writeInstallFile(t, path, []byte(`{"mcpServers":{"trvl":{"command":"/old/trvl","args":["mcp"]}}}`))
	return path
}

// Exit status, config result x skill result. Each cell is one test below.

func TestInstallSkill_FreshHomeInstallsConfigAndSkill(t *testing.T) {
	setInstallTestHome(t)
	var err error
	out := captureStdout(t, func() { err = runInstall("claude-code", false, false) })
	if err != nil {
		t.Fatalf("runInstall: %v", err)
	}
	if got := readInstallFile(t, installSkillPath(t)); got != string(trvl.SkillMarkdown()) {
		t.Error("skill file differs from the embedded skill")
	}
	if _, err := os.Stat(installConfigPath(t, "claude-code")); err != nil {
		t.Errorf("config not written: %v", err)
	}
	if !strings.Contains(out, "skill: installed "+installSkillPath(t)) {
		t.Errorf("output lacks the skill line:\n%s", out)
	}
}

// The config entry exists, so the old early return would have stopped there: the
// skill is installed all the same.
func TestInstallSkill_ConfigAlreadyThereStillInstallsTheSkill(t *testing.T) {
	setInstallTestHome(t)
	cfg := preexistingConfig(t)
	before := readInstallFile(t, cfg)
	var err error
	out := captureStdout(t, func() { err = runInstall("claude-code", false, false) })
	if err != nil {
		t.Fatalf("runInstall: %v", err)
	}
	if readInstallFile(t, installSkillPath(t)) != string(trvl.SkillMarkdown()) {
		t.Error("skill not installed on the already-installed path")
	}
	if readInstallFile(t, cfg) != before {
		t.Error("an existing config entry was rewritten without --force")
	}
	if !strings.Contains(out, "already installed") {
		t.Errorf("output lacks the config line:\n%s", out)
	}
}

func TestInstallSkill_IdenticalSkillIsUpToDate(t *testing.T) {
	setInstallTestHome(t)
	preexistingConfig(t)
	writeInstallFile(t, installSkillPath(t), trvl.SkillMarkdown())
	var err error
	out := captureStdout(t, func() { err = runInstall("claude-code", false, false) })
	if err != nil {
		t.Fatalf("runInstall: %v", err)
	}
	if !strings.Contains(out, "skill: up to date") {
		t.Errorf("output lacks the up-to-date line:\n%s", out)
	}
}

// A differing skill file is not replaced without --force: the config part is still
// applied, the skill is reported, and the exit status is non-zero.
func TestInstallSkill_DifferingSkillWithoutForceFailsTheExit(t *testing.T) {
	setInstallTestHome(t)
	writeInstallFile(t, installSkillPath(t), []byte("an edited skill\n"))
	var err error
	out := captureStdout(t, func() { err = runInstall("claude-code", false, false) })
	if err == nil {
		t.Fatal("runInstall returned nil with a differing skill file")
	}
	if got := readInstallFile(t, installSkillPath(t)); got != "an edited skill\n" {
		t.Errorf("the differing skill was replaced without --force: %q", got)
	}
	if _, statErr := os.Stat(installConfigPath(t, "claude-code")); statErr != nil {
		t.Error("the config part was not applied")
	}
	for _, want := range []string{"skill: differs (not replaced) " + installSkillPath(t), "--force", "move"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// --force is documented as replacing both the config entry and a differing skill
// file, in the flag text and in the long help.
func TestInstallHelpSaysForceReplacesBoth(t *testing.T) {
	cmd := mcpInstallCmd()
	usage := cmd.Flags().Lookup("force").Usage
	if !strings.Contains(usage, "skill") || !strings.Contains(usage, "config") {
		t.Errorf("--force usage = %q, want it to mention the config entry and the skill file", usage)
	}
	if !strings.Contains(cmd.Long, "--client claude-code") || !strings.Contains(cmd.Long, "skill") {
		t.Error("the long help does not say that --client claude-code installs the skill")
	}
}

// --force replaces both the config entry and a differing skill file.
func TestInstallSkill_ForceReplacesBoth(t *testing.T) {
	setInstallTestHome(t)
	cfg := preexistingConfig(t)
	writeInstallFile(t, installSkillPath(t), []byte("an edited skill\n"))
	var err error
	out := captureStdout(t, func() { err = runInstall("claude-code", true, false) })
	if err != nil {
		t.Fatalf("runInstall --force: %v", err)
	}
	if readInstallFile(t, installSkillPath(t)) != string(trvl.SkillMarkdown()) {
		t.Error("--force did not replace the differing skill")
	}
	if strings.Contains(readInstallFile(t, cfg), "/old/trvl") {
		t.Error("--force did not rewrite the config entry")
	}
	if !strings.Contains(out, "skill: replaced") {
		t.Errorf("output lacks the replaced line:\n%s", out)
	}
}
