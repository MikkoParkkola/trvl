package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl"
)

func skillBytesForTest() []byte { return trvl.SkillMarkdown() }

func skipIfCannotRestrictWrites(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder the user cannot write to")
	}
}

// A symlink under ~/.claude/skills is a refusal: the config part is applied, the
// exit status is non-zero, and nothing behind the link changes.
func TestInstallSkill_SymlinkIsRefusedAndFailsTheExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	setInstallTestHome(t)
	outside := t.TempDir()
	linked := filepath.Join(filepath.Dir(filepath.Dir(installSkillPath(t))), "trvl")
	if err := os.MkdirAll(filepath.Dir(linked), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, linked); err != nil {
		t.Fatal(err)
	}
	for _, force := range []bool{false, true} {
		var err error
		out := captureStdout(t, func() { err = runInstall("claude-code", force, false) })
		if err == nil {
			t.Errorf("force=%v: runInstall returned nil for a symlinked skill folder", force)
		}
		if entries, _ := os.ReadDir(outside); len(entries) != 0 {
			t.Errorf("force=%v: a file was written behind the link", force)
		}
		if !strings.Contains(out, linked) {
			t.Errorf("force=%v: output does not name %s:\n%s", force, linked, out)
		}
		if _, statErr := os.Stat(installConfigPath(t, "claude-code")); statErr != nil {
			t.Errorf("force=%v: the config part was not applied", force)
		}
	}
}

// First run: the config lands and the skill write fails. After the blockage is
// removed a second run installs the skill, and the config file stays as it was
// (one trvl entry, not rewritten, not doubled).
func TestInstallSkill_RetryAfterAFailedSkillWrite(t *testing.T) {
	skipIfCannotRestrictWrites(t)
	setInstallTestHome(t)
	skillsDir := filepath.Dir(filepath.Dir(installSkillPath(t)))
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(skillsDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(skillsDir, 0o755) })

	var err error
	captureStdout(t, func() { err = runInstall("claude-code", false, false) })
	if err == nil {
		t.Fatal("runInstall returned nil although the skill could not be written")
	}
	cfg := installConfigPath(t, "claude-code")
	afterFirst := readInstallFile(t, cfg)
	if !strings.Contains(afterFirst, `"trvl"`) {
		t.Fatal("the config part was not applied before the skill failed")
	}

	if err := os.Chmod(skillsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := captureStdout(t, func() { err = runInstall("claude-code", false, false) })
	if err != nil {
		t.Fatalf("second run after removing the blockage: %v", err)
	}
	if _, statErr := os.Stat(installSkillPath(t)); statErr != nil {
		t.Error("the second run did not install the skill")
	}
	if got := readInstallFile(t, cfg); got != afterFirst || strings.Count(got, `"trvl"`) != 1 {
		t.Errorf("config changed or doubled on the second run:\n%s", got)
	}
	if !strings.Contains(out, "already installed") {
		t.Errorf("the second run did not report the config as already installed:\n%s", out)
	}
}

// The config file (or its backup) is a link that ends at a skill file: writing the
// config would create that skill file and the skill write would then replace it,
// reporting success. Both destinations are refused before any write.
func TestInstallSkill_ConfigPathThatResolvesToASkillFileIsRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	for name, setup := range map[string]func(t *testing.T, cfg, dest string){
		"config is a dangling link": func(t *testing.T, cfg, dest string) {
			if err := os.Symlink(dest, cfg); err != nil {
				t.Fatal(err)
			}
		},
		"backup is a dangling link": func(t *testing.T, cfg, dest string) {
			writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
			if err := os.Symlink(dest, cfg+".trvl.bak"); err != nil {
				t.Fatal(err)
			}
		},
		"config link goes through two hops": func(t *testing.T, cfg, dest string) {
			hop := filepath.Join(filepath.Dir(cfg), "hop.json")
			if err := os.Symlink(dest, hop); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(hop, cfg); err != nil {
				t.Fatal(err)
			}
		},
	} {
		for _, dest := range []string{"skills/trvl/SKILL.md", "skills/trvl.md"} {
			setInstallTestHome(t)
			home, _ := os.UserHomeDir()
			target := filepath.Join(home, ".claude", filepath.FromSlash(dest))
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			setup(t, installConfigPath(t, "claude-code"), target)

			var err error
			out := captureStdout(t, func() { err = runInstall("claude-code", false, false) })
			if err == nil {
				t.Errorf("%s -> %s: runInstall returned nil", name, dest)
			}
			if _, statErr := os.Lstat(target); !os.IsNotExist(statErr) {
				t.Errorf("%s -> %s: a file appeared at the skill path (%v)\n%s", name, dest, statErr, out)
			}
			if _, statErr := os.Lstat(installSkillPath(t)); !os.IsNotExist(statErr) {
				t.Errorf("%s -> %s: the skill was written despite the refusal", name, dest)
			}
		}
	}
}

// A config that cannot be read is a plan error: nothing is written, the skill included.
func TestInstallSkill_ConfigPlanErrorWritesNothing(t *testing.T) {
	setInstallTestHome(t)
	writeInstallFile(t, installConfigPath(t, "claude-code"), []byte("{not json"))
	var err error
	captureStdout(t, func() { err = runInstall("claude-code", false, false) })
	if err == nil {
		t.Fatal("runInstall returned nil for an unreadable config")
	}
	if _, statErr := os.Stat(installSkillPath(t)); !os.IsNotExist(statErr) {
		t.Errorf("the skill was written despite a config plan error: %v", statErr)
	}
}

// A config write that fails after planning still lets the skill install; the exit is non-zero.
func TestInstallSkill_ConfigWriteFailureStillInstallsTheSkill(t *testing.T) {
	skipIfCannotRestrictWrites(t)
	setInstallTestHome(t)
	cfg := installConfigPath(t, "claude-code")
	writeInstallFile(t, cfg, []byte(`{"mcpServers":{}}`))
	if err := os.Chmod(cfg, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(cfg, 0o600) })
	var err error
	captureStdout(t, func() { err = runInstall("claude-code", false, false) })
	if err == nil {
		t.Fatal("runInstall returned nil although the config write failed")
	}
	if readInstallFile(t, installSkillPath(t)) == "" {
		t.Error("the skill was not installed after a config write failure")
	}
}

// Other clients have no skill step: no ~/.claude folder appears.
func TestInstallSkill_OtherClientsTouchNoSkill(t *testing.T) {
	for _, client := range []string{"claude-desktop", "cursor", "windsurf", "codex", "gemini"} {
		setInstallTestHome(t)
		home, _ := os.UserHomeDir()
		var err error
		captureStdout(t, func() { err = runInstall(client, false, false) })
		if err != nil {
			t.Fatalf("%s: %v", client, err)
		}
		if _, statErr := os.Stat(filepath.Join(home, ".claude", "skills")); !os.IsNotExist(statErr) {
			t.Errorf("%s: a skills folder appeared (%v)", client, statErr)
		}
	}
}

// A dry run shows what both halves would do and changes nothing, whatever state
// the skill file is in.
func TestInstallSkill_DryRunWritesNothing(t *testing.T) {
	for name, setup := range map[string]func(*testing.T){
		"absent":    func(*testing.T) {},
		"identical": func(t *testing.T) { writeInstallFile(t, installSkillPath(t), skillBytesForTest()) },
		"differing": func(t *testing.T) { writeInstallFile(t, installSkillPath(t), []byte("edited\n")) },
	} {
		for _, force := range []bool{false, true} {
			setInstallTestHome(t)
			setup(t)
			home, _ := os.UserHomeDir()
			before := walkHome(t, home)
			var err error
			out := captureStdout(t, func() { err = runInstall("claude-code", force, true) })
			if err != nil {
				t.Fatalf("%s force=%v dry run: %v", name, force, err)
			}
			if after := walkHome(t, home); after != before {
				t.Errorf("%s force=%v: the dry run changed the home:\n%s\n%s", name, force, before, after)
			}
			if !strings.Contains(out, "skill:") || !strings.Contains(out, "Would write to") {
				t.Errorf("%s force=%v: the dry run does not show both halves:\n%s", name, force, out)
			}
		}
	}
}

// The flat ~/.claude/skills/trvl.md is named and never touched.
func TestInstallSkill_LegacyFlatFileIsNamedAndUntouched(t *testing.T) {
	setInstallTestHome(t)
	home, _ := os.UserHomeDir()
	legacy := filepath.Join(home, ".claude", "skills", "trvl.md")
	writeInstallFile(t, legacy, []byte("legacy copy\n"))
	var err error
	out := captureStdout(t, func() { err = runInstall("claude-code", false, false) })
	if err != nil {
		t.Fatal(err)
	}
	if readInstallFile(t, legacy) != "legacy copy\n" {
		t.Error("the legacy flat file was changed")
	}
	if !strings.Contains(out, legacy) || !strings.Contains(out, "second copy") {
		t.Errorf("output does not name the legacy file as a second copy:\n%s", out)
	}
}

func walkHome(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		b.WriteString(rel)
		if info.Mode().IsRegular() {
			data, _ := os.ReadFile(path)
			b.WriteString("=" + string(data))
		}
		b.WriteString(";")
		return nil
	})
	return b.String()
}
