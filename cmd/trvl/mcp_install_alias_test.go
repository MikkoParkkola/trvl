package main

import (
	"bytes"
	"errors"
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
		"dangling config, aliased parent": func(t *testing.T, home string) {
			if err := os.MkdirAll(filepath.Dir(skill(home)), 0o755); err != nil {
				t.Fatal(err)
			}
			mustSymlink(t, filepath.Join(home, ".claude", "skills"), filepath.Join(home, "alias"))
			mustSymlink(t, filepath.Join(home, "alias", "trvl", "SKILL.md"), cfgOf(home))
		},
		"dangling config, spelled with dots": func(t *testing.T, home string) {
			if err := os.MkdirAll(filepath.Dir(skill(home)), 0o755); err != nil {
				t.Fatal(err)
			}
			// filepath.Join would remove the dot-dot: spell the target by hand.
			target := home + "/.claude/../.claude/skills/trvl/SKILL.md"
			mustSymlink(t, target, cfgOf(home))
			if got, err := os.Readlink(cfgOf(home)); err != nil || !strings.Contains(got, "..") {
				t.Fatalf("the link must keep its dot-dot: %q (%v)", got, err)
			}
		},
		"dangling config to the legacy path": func(t *testing.T, home string) {
			if err := os.MkdirAll(filepath.Dir(legacy(home)), 0o755); err != nil {
				t.Fatal(err)
			}
			mustSymlink(t, legacy(home), cfgOf(home))
		},
		"dangling backup to the skill path": func(t *testing.T, home string) {
			if err := os.MkdirAll(filepath.Dir(skill(home)), 0o755); err != nil {
				t.Fatal(err)
			}
			writeInstallFile(t, cfgOf(home), []byte(`{"mcpServers":{}}`))
			mustSymlink(t, skill(home), cfgOf(home)+".trvl.bak")
		},
		"dangling backup to the legacy path": func(t *testing.T, home string) {
			if err := os.MkdirAll(filepath.Dir(legacy(home)), 0o755); err != nil {
				t.Fatal(err)
			}
			writeInstallFile(t, cfgOf(home), []byte(`{"mcpServers":{}}`))
			mustSymlink(t, legacy(home), cfgOf(home)+".trvl.bak")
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
		// An existing file is compared by identity before any write; a name that
		// holds nothing but a link is created exclusively and refused.
		want := "is the same file as the skill file"
		if strings.HasPrefix(name, "dangling") {
			want = "refusing to create"
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: wrong diagnostic (want %q): %v", name, want, err)
		}
		for _, p := range []string{skill(home), legacy(home), cfgOf(home), cfgOf(home) + ".trvl.bak"} {
			if wantData, existed := before[p]; existed {
				if got, readErr := os.ReadFile(p); readErr != nil || string(got) != wantData {
					t.Errorf("%s: %s changed to %q (%v)", name, p, got, readErr)
				}
			}
		}
		// A skill or legacy file that was absent stays absent.
		for _, p := range []string{skill(home), legacy(home)} {
			if _, existed := before[p]; !existed {
				if _, statErr := os.Lstat(p); !os.IsNotExist(statErr) {
					t.Errorf("%s: %s appeared despite the refusal (%v)", name, p, statErr)
				}
			}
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

// A dry run reports a dangling link the way the real run treats it: refused.
func TestInstallSkill_DryRunRefusesADanglingConfigLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	setInstallTestHome(t)
	home, _ := os.UserHomeDir()
	if err := os.Symlink(filepath.Join(home, "nowhere"), installConfigPath(t, "claude-code")); err != nil {
		t.Fatal(err)
	}
	var err error
	out := captureStdout(t, func() { err = runInstall("claude-code", false, true) })
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !strings.Contains(out, "config: refused (planned)") || strings.Contains(out, "Would write") {
		t.Errorf("the dry run must show the refusal the real run gives:\n%s", out)
	}
}

// A plain write failure on the config (permissions) is not a name collision: the
// skill still installs, and the exit status is non-zero.
func TestInstallSkill_ConfigPermissionErrorStillInstallsTheSkill(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	setInstallTestHome(t)
	home, _ := os.UserHomeDir()
	skillDir := filepath.Join(home, ".claude", "skills", "trvl")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(home, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(home, 0o755) })
	var err error
	out := captureStdout(t, func() { err = runInstall("claude-code", false, false) })
	if err == nil {
		t.Fatalf("expected an error\n%s", out)
	}
	if strings.Contains(err.Error(), "refusing") {
		t.Errorf("a permission error was reported as a refusal: %v", err)
	}
	if got, readErr := os.ReadFile(filepath.Join(skillDir, "SKILL.md")); readErr != nil || string(got) != string(trvl.SkillMarkdown()) {
		t.Errorf("the skill was not installed (%v)", readErr)
	}
}

// The identity check on the open handle is exercised directly, without the
// preflight in front of it: a file that is the same as a protected one is refused
// before it is truncated.
func TestWriteDestination_OpenHandleIdentityCheckRefusesBeforeTruncating(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest")
	protected := filepath.Join(dir, "protected")
	writeInstallFile(t, dest, []byte("original"))
	if err := os.Link(dest, protected); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	err := writeDestination(dest, []byte("new"), []string{protected})
	if err == nil || !strings.Contains(err.Error(), "is the same file as the skill file") {
		t.Fatalf("expected a collision refusal, got %v", err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "original" {
		t.Errorf("the file was truncated or written: %q", got)
	}
}

type failingCloser struct{ closed int }

// A report that cannot be written to stdout is an error, not a silent loss.
func TestFlushOutput_ReturnsTheWriteError(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close() // writes to a closed file fail
	orig := os.Stdout
	os.Stdout = f
	defer func() { os.Stdout = orig }()
	var buf bytes.Buffer
	buf.WriteString("report")
	if err := flushOutput(&buf); err == nil {
		t.Error("a failed write of the report was not reported")
	}
}

func (f *failingCloser) Write(p []byte) (int, error) { return len(p), nil }
func (f *failingCloser) Close() error {
	f.closed++
	return errors.New("close failed")
}

// A Close that fails after a good write is a failed write, and Close runs once.
func TestWriteAndClose_ReturnsTheCloseError(t *testing.T) {
	w := &failingCloser{}
	err := writeAndClose(w, []byte("data"))
	if err == nil || !strings.Contains(err.Error(), "close failed") {
		t.Fatalf("close error lost: %v", err)
	}
	if w.closed != 1 {
		t.Errorf("Close called %d times, want 1", w.closed)
	}
}
