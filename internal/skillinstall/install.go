// Package skillinstall installs trvl's Claude Code skill under ~/.claude/skills.
//
// The rule (MIK-11111, skill-installer-rule revision 2): the installer never
// decides that an existing file is "ours". It writes the skill when the file is
// absent; a differing file is replaced only when the caller passes force. There
// is no marker file and no backup, and nothing is moved, copied aside or deleted.
package skillinstall

// Action is what an install would do to the skill file.
type Action string

// The plan outcomes. ActionDiffers and ActionRefused leave the file as it is.
const (
	ActionWrite    Action = "installed"
	ActionUpToDate Action = "up to date"
	ActionDiffers  Action = "differs (not replaced)"
	ActionReplace  Action = "replaced"
	ActionRefused  Action = "refused"
)

// Plan is the result of looking at the target without writing anything.
type Plan struct {
	Action Action
	// Path is the skill file: <home>/.claude/skills/trvl/SKILL.md.
	Path string
	// Refusal names the path and the reason when Action is ActionRefused.
	Refusal string
	// Legacy is the flat <home>/.claude/skills/trvl.md when it exists. It is never touched.
	Legacy string

	skill []byte
}

// PlanInstall inspects the target under home and reports what Apply would do.
// It writes nothing.
func PlanInstall(home string, skill []byte, force bool) (Plan, error) {
	return Plan{}, nil
}

// Apply performs the plan. Only ActionWrite and ActionReplace write anything.
func (p Plan) Apply() error {
	return nil
}
