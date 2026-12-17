// Package trvl exists only so that the server can embed a file that must sit at
// the module root: the canonical skill under .claude/skills.
package trvl

import (
	_ "embed"
	"slices"
)

//go:embed .claude/skills/trvl.md
var skillMarkdown []byte

// SkillMarkdown returns the embedded skill file (.claude/skills/trvl.md). It
// exists only so the server can embed a file that must sit at the module root;
// nothing else is exported from this package. The caller gets its own copy.
func SkillMarkdown() []byte {
	return slices.Clone(skillMarkdown)
}
