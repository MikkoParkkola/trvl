package skillinstall

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func skipWithoutSymlinks(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
}

// A link at any component under the home directory is a refusal that names the
// path, with and without force, and nothing behind the link is touched.
func TestSymlinkAtEachComponentIsRefused(t *testing.T) {
	skipWithoutSymlinks(t)
	for _, force := range []bool{false, true} {
		for _, link := range []string{".claude", ".claude/skills", ".claude/skills/trvl", ".claude/skills/trvl/SKILL.md"} {
			home := t.TempDir()
			outside := t.TempDir()
			guard := filepath.Join(outside, "keep.txt")
			writeFile(t, guard, []byte("untouched"))
			linkPath := filepath.Join(home, filepath.FromSlash(link))
			if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
				t.Fatal(err)
			}
			dest := outside
			if strings.HasSuffix(link, "SKILL.md") {
				dest = guard
			}
			if err := os.Symlink(dest, linkPath); err != nil {
				t.Fatal(err)
			}

			p := mustPlan(t, home, force)
			if p.Action != ActionRefused || !strings.Contains(p.Refusal, linkPath) {
				t.Errorf("link %s force=%v: plan = %+v, want a refusal naming %s", link, force, p, linkPath)
			}
			if err := p.Apply(); err != nil {
				t.Errorf("link %s: Apply on a refusal = %v, want nil and no write", link, err)
			}
			if got := readFile(t, guard); string(got) != "untouched" {
				t.Errorf("link %s force=%v: file behind the link changed to %q", link, force, got)
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 1 {
				t.Errorf("link %s force=%v: %d entries behind the link, want 1", link, force, len(entries))
			}
		}
	}
}

// Links above the home directory are none of the installer's business: the
// system hands out the home path, and macOS itself routes /tmp and /var through
// links. Only what lies below the home directory is checked.
func TestHomeBehindALinkIsFine(t *testing.T) {
	skipWithoutSymlinks(t)
	real := t.TempDir()
	linkHome := filepath.Join(t.TempDir(), "home-link")
	if err := os.Symlink(real, linkHome); err != nil {
		t.Fatal(err)
	}
	p := mustPlan(t, linkHome, false)
	if p.Action != ActionWrite {
		t.Fatalf("plan = %+v, want an install behind a linked home", p)
	}
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readFile(t, target(real)), skillBytes) {
		t.Error("skill not written behind the linked home")
	}
}

func TestExistingSkillPathMustBeARegularFile(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(target(home), 0o755); err != nil { // a folder where the file belongs
		t.Fatal(err)
	}
	for _, force := range []bool{false, true} {
		p := mustPlan(t, home, force)
		if p.Action != ActionRefused || !strings.Contains(p.Refusal, target(home)) {
			t.Errorf("force=%v: plan = %+v, want a refusal naming the path", force, p)
		}
	}
}

// A failed write leaves the old file in place and no temp file behind.
func TestFailedWriteLeavesTheOldFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a read-only folder that the user cannot write")
	}
	home := t.TempDir()
	old := []byte("the working skill\n")
	writeFile(t, target(home), old)
	dir := filepath.Dir(target(home))
	p := mustPlan(t, home, true)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := p.Apply(); err == nil {
		t.Fatal("Apply into a read-only folder returned nil")
	}
	_ = os.Chmod(dir, 0o755)
	if !bytes.Equal(readFile(t, target(home)), old) {
		t.Error("the old skill was damaged by a failed write")
	}
	assertNoTemps(t, dir)
}

// The flat ~/.claude/skills/trvl.md is reported and never touched.
func TestLegacyFlatFileIsReportedAndUntouched(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".claude", "skills", "trvl.md")
	writeFile(t, legacy, []byte("legacy flat copy\n"))
	for _, force := range []bool{false, true} {
		p := mustPlan(t, home, force)
		if p.Legacy != legacy {
			t.Errorf("force=%v: Legacy = %q, want %q", force, p.Legacy, legacy)
		}
		if err := p.Apply(); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, legacy); string(got) != "legacy flat copy\n" {
			t.Errorf("legacy file changed to %q", got)
		}
	}
	if p := mustPlan(t, t.TempDir(), false); p.Legacy != "" {
		t.Errorf("Legacy = %q for a home without one", p.Legacy)
	}
}

// The legacy-file probe never walks a linked folder: a link at .claude or skills
// is refused before anything behind it is looked at.
func TestLegacyProbeStaysOutOfLinkedFolders(t *testing.T) {
	skipWithoutSymlinks(t)
	for _, linkAt := range []string{".claude", ".claude/skills"} {
		home := t.TempDir()
		outside := t.TempDir()
		behind := outside
		if linkAt == ".claude" {
			behind = filepath.Join(outside, "skills")
		}
		writeFile(t, filepath.Join(behind, "trvl.md"), []byte("someone else's file\n"))
		linkPath := filepath.Join(home, filepath.FromSlash(linkAt))
		if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, linkPath); err != nil {
			t.Fatal(err)
		}
		p := mustPlan(t, home, false)
		if p.Action != ActionRefused {
			t.Fatalf("link at %s: plan = %+v, want a refusal", linkAt, p)
		}
		if p.Legacy != "" {
			t.Errorf("link at %s: Legacy = %q, a file behind the link was probed", linkAt, p.Legacy)
		}
	}
}

// A rename that fails after the temp file exists leaves no staging file behind
// and the target as it was.
func TestFailedRenameLeavesNoStagingFile(t *testing.T) {
	home := t.TempDir()
	p := mustPlan(t, home, false)
	if p.Action != ActionWrite {
		t.Fatalf("plan = %+v", p)
	}
	// Something appears at the target between planning and writing (out of the
	// installer's guarantees), so the rename onto it fails.
	if err := os.MkdirAll(p.Path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := p.Apply(); err == nil {
		t.Fatal("Apply returned nil although the rename failed")
	}
	entries, err := os.ReadDir(filepath.Dir(p.Path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "SKILL.md" || !entries[0].IsDir() {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("folder holds %v, want only the untouched SKILL.md folder (no staging file)", names)
	}
}

// The installer package is the one place that knows where the legacy flat file
// lives: the plan names it whether or not it exists.
func TestPlanNamesTheLegacyPathEvenWhenAbsent(t *testing.T) {
	home := t.TempDir()
	p := mustPlan(t, home, false)
	if want := filepath.Join(home, ".claude", "skills", "trvl.md"); p.LegacyPath != want {
		t.Errorf("LegacyPath = %q, want %q", p.LegacyPath, want)
	}
	if p.Legacy != "" {
		t.Errorf("Legacy = %q for a home without the flat file", p.Legacy)
	}
}

// Planning writes nothing in any case.
func TestPlanningNeverWrites(t *testing.T) {
	for name, setup := range map[string]func(home string){
		"absent":    func(string) {},
		"identical": func(h string) { writeFile(t, target(h), skillBytes) },
		"different": func(h string) { writeFile(t, target(h), []byte("older\n")) },
	} {
		for _, force := range []bool{false, true} {
			home := t.TempDir()
			setup(home)
			before := snapshot(t, home)
			mustPlan(t, home, force)
			if after := snapshot(t, home); after != before {
				t.Errorf("%s force=%v: planning changed the home:\n before %s\n after  %s", name, force, before, after)
			}
		}
	}
}

// snapshot lists every path and file content under dir, for before/after checks.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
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
