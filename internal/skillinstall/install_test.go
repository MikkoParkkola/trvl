package skillinstall

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

var skillBytes = []byte("---\nname: trvl\ndescription: test skill\n---\n\nbody v2\n")

// target is the skill file under a home directory.
func target(home string) string {
	return filepath.Join(home, ".claude", "skills", "trvl", "SKILL.md")
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustPlan(t *testing.T, home string, force bool) Plan {
	t.Helper()
	p, err := PlanInstall(home, skillBytes, force)
	if err != nil {
		t.Fatalf("PlanInstall: %v", err)
	}
	return p
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// An install into an empty home creates .claude, skills and trvl in the write
// phase and writes the skill; planning alone writes nothing.
func TestAbsentIsWrittenIntoAnEmptyHome(t *testing.T) {
	home := t.TempDir()
	p := mustPlan(t, home, false)
	if p.Action != ActionWrite || p.Path != target(home) {
		t.Fatalf("plan = %+v, want %s at %s", p, ActionWrite, target(home))
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Fatalf("planning wrote %d entries into the home", len(entries))
	}
	if err := p.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !bytes.Equal(readFile(t, target(home)), skillBytes) {
		t.Error("skill bytes differ from what was installed")
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(target(home)); info.Mode().Perm() != 0o644 {
			t.Errorf("mode = %v, want 0644", info.Mode().Perm())
		}
	}
	assertNoTemps(t, filepath.Dir(target(home)))
}

func assertNoTemps(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "SKILL.md" {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("folder holds %v, want only SKILL.md (no temp, marker or backup)", names)
	}
}

func TestIdenticalIsUpToDateAndNothingIsWritten(t *testing.T) {
	home := t.TempDir()
	writeFile(t, target(home), skillBytes)
	before, _ := os.Stat(target(home))
	p := mustPlan(t, home, false)
	if p.Action != ActionUpToDate {
		t.Fatalf("action = %s, want %s", p.Action, ActionUpToDate)
	}
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(target(home))
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("an identical file was rewritten")
	}
	assertNoTemps(t, filepath.Dir(target(home)))
}

func TestDifferentWithoutForceIsLeftAlone(t *testing.T) {
	home := t.TempDir()
	old := []byte("an older or edited skill\n")
	writeFile(t, target(home), old)
	p := mustPlan(t, home, false)
	if p.Action != ActionDiffers {
		t.Fatalf("action = %s, want %s", p.Action, ActionDiffers)
	}
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readFile(t, target(home)), old) {
		t.Error("a differing file was replaced without --force")
	}
	assertNoTemps(t, filepath.Dir(target(home)))
}

func TestDifferentWithForceIsReplaced(t *testing.T) {
	home := t.TempDir()
	writeFile(t, target(home), []byte("an older or edited skill\n"))
	p := mustPlan(t, home, true)
	if p.Action != ActionReplace {
		t.Fatalf("action = %s, want %s", p.Action, ActionReplace)
	}
	if err := p.Apply(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readFile(t, target(home)), skillBytes) {
		t.Error("the file was not replaced under --force")
	}
	assertNoTemps(t, filepath.Dir(target(home)))
}
