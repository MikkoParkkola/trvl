package trvl

import (
	"os"
	"testing"
)

// SkillMarkdown is the canonical skill file, byte for byte.
func TestSkillMarkdownIsTheCanonicalFile(t *testing.T) {
	want, err := os.ReadFile(".claude/skills/trvl.md")
	if err != nil {
		t.Fatal(err)
	}
	got := SkillMarkdown()
	if len(got) == 0 || string(got) != string(want) {
		t.Fatalf("SkillMarkdown() = %d bytes, want the %d bytes of .claude/skills/trvl.md", len(got), len(want))
	}
}

// A caller that edits the returned slice must not change what the server serves.
func TestSkillMarkdownReturnsACopy(t *testing.T) {
	first := SkillMarkdown()
	first[0] ^= 0xff
	if again := SkillMarkdown(); again[0] == first[0] {
		t.Error("mutating the returned slice changed the embedded skill")
	}
}
