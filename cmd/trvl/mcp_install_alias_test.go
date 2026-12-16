package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl"
)

// "Same file" is decided by identity (resolved path, or device and inode), not by
// how a path is spelled. Each case aims the config, or its backup, at a skill file
// through some alias; the install must refuse before any write and leave the
// skill file as it was.
func TestInstallSkill_ConfigAliasesOfASkillFileAreRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("link creation needs privileges on Windows")
	}
	type setupFn func(t *testing.T, home string)
	skill := func(home string) string { return filepath.Join(home, ".claude", "skills", "trvl", "SKILL.md") }
	legacy := func(home string) string { return filepath.Join(home, ".claude", "skills", "trvl.md") }
	cfgOf := func(home string) string { return filepath.Join(home, ".claude.json") }
	mustSymlink := func(t *testing.T, target, link string) {
		t.Helper()
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	mustLink := func(t *testing.T, target, link string) {
		t.Helper()
		if err := os.Link(target, link); err != nil {
			t.Skipf("hard links unavailable: %v", err)
		}
	}
	cases := map[string]setupFn{
		"aliased parent, skill present": func(t *testing.T, home string) {
			writeInstallFile(t, skill(home), trvl.SkillMarkdown())
			mustSymlink(t, filepath.Join(home, ".claude", "skills"), filepath.Join(home, "alias"))
			mustSymlink(t, filepath.Join(home, "alias", "trvl", "SKILL.md"), cfgOf(home))
		},
		"aliased parent, skill absent": func(t *testing.T, home string) {
			if err := os.MkdirAll(filepath.Dir(skill(home)), 0o755); err != nil {
				t.Fatal(err)
			}
			mustSymlink(t, filepath.Join(home, ".claude", "skills"), filepath.Join(home, "alias"))
			mustSymlink(t, filepath.Join(home, "alias", "trvl", "SKILL.md"), cfgOf(home))
		},
		"aliased parent spelled with dots": func(t *testing.T, home string) {
			if err := os.MkdirAll(filepath.Dir(skill(home)), 0o755); err != nil {
				t.Fatal(err)
			}
			mustSymlink(t, filepath.Join(home, ".claude", "..", ".claude", "skills", "trvl", "SKILL.md"), cfgOf(home))
		},
		"config is a hard link to the skill": func(t *testing.T, home string) {
			writeInstallFile(t, skill(home), trvl.SkillMarkdown())
			mustLink(t, skill(home), cfgOf(home))
		},
		"backup is a hard link to the skill": func(t *testing.T, home string) {
			writeInstallFile(t, skill(home), trvl.SkillMarkdown())
			writeInstallFile(t, cfgOf(home), []byte(`{"mcpServers":{}}`))
			mustLink(t, skill(home), cfgOf(home)+".trvl.bak")
		},
		"config is a hard link to the legacy file": func(t *testing.T, home string) {
			writeInstallFile(t, legacy(home), []byte("legacy copy\n"))
			mustLink(t, legacy(home), cfgOf(home))
		},
	}
	for name, setup := range cases {
		setInstallTestHome(t)
		home, _ := os.UserHomeDir()
		setup(t, home)
		before := map[string]string{}
		for _, p := range []string{skill(home), legacy(home), cfgOf(home), cfgOf(home) + ".trvl.bak"} {
			if b, err := os.ReadFile(p); err == nil {
				before[p] = string(b)
			}
		}

		var err error
		out := captureStdout(t, func() { err = runInstall("claude-code", false, false) })
		if err == nil {
			t.Errorf("%s: runInstall returned nil\n%s", name, out)
			continue
		}
		if strings.Contains(out, "Installed") {
			t.Errorf("%s: reported an install:\n%s", name, out)
		}
		if _, existed := before[skill(home)]; existed || name == "config is a hard link to the legacy file" {
			// Existing files are compared by identity before any write.
			if !strings.Contains(err.Error(), "is the same file as the skill file") {
				t.Errorf("%s: wrong diagnostic: %v", name, err)
			}
			for p, want := range before {
				if got, readErr := os.ReadFile(p); readErr != nil || string(got) != want {
					t.Errorf("%s: %s changed to %q (%v)", name, p, got, readErr)
				}
			}
			continue
		}
		// A destination that did not exist is proven after the writes.
		if !strings.Contains(err.Error(), "verification failed") ||
			!strings.Contains(err.Error(), cfgOf(home)) || !strings.Contains(err.Error(), "SKILL.md") {
			t.Errorf("%s: wrong diagnostic: %v", name, err)
		}
	}
}

// In a dry run the refusal is part of the plan: it is printed and the command
// exits clean, like every other dry-run finding.
func TestInstallSkill_DryRunPrintsAConfigCollisionAsAPlannedRefusal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	setInstallTestHome(t)
	home, _ := os.UserHomeDir()
	skillDir := filepath.Join(home, ".claude", "skills", "trvl")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeInstallFile(t, filepath.Join(skillDir, "SKILL.md"), trvl.SkillMarkdown())
	if err := os.Link(filepath.Join(skillDir, "SKILL.md"), installConfigPath(t, "claude-code")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	var err error
	out := captureStdout(t, func() { err = runInstall("claude-code", false, true) })
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !strings.Contains(out, "config: refused (planned)") || !strings.Contains(out, "skill: skipped (config refused)") {
		t.Errorf("the dry run does not show the planned refusal and the skipped skill:\n%s", out)
	}
	if got, _ := os.ReadFile(filepath.Join(skillDir, "SKILL.md")); string(got) != string(trvl.SkillMarkdown()) {
		t.Errorf("the dry run changed the skill file")
	}
}

// A backup is checked only when this run would write one: a repeat install that
// changes nothing succeeds even if an old backup file is a link to the skill.
func TestInstallSkill_RepeatInstallIgnoresBackupLinkedToSkill(t *testing.T) {
	setInstallTestHome(t)
	home, _ := os.UserHomeDir()
	cfg := installConfigPath(t, "claude-code")
	if err := runInstall("claude-code", false, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(home, ".claude", "skills", "trvl", "SKILL.md"), cfg+".trvl.bak"); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if err := runInstall("claude-code", false, false); err != nil {
		t.Errorf("repeat install failed: %v", err)
	}
}
