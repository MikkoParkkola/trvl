// Package skillinstall installs trvl's Claude Code skill under ~/.claude/skills.
//
// The rule (MIK-11111, skill-installer-rule revision 2): the installer never
// decides that an existing file is "ours". It writes the skill when the file is
// absent; a differing file is replaced only when the caller passes force. There
// is no marker file and no backup, and nothing is moved, copied aside or deleted.
package skillinstall

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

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
	// LegacyPath is where that flat file lives, whether or not it exists.
	LegacyPath string

	skill []byte
}

// PlanInstall inspects the target under home and reports what Apply would do.
// It writes nothing.
//
// Every component below home (.claude, skills, trvl and SKILL.md) is checked
// with Lstat, so a link is seen and not followed; any link is a refusal naming
// its path. The home directory itself, and anything at or above it, is not
// examined: the system hands out the home path, and some systems route it
// through links by design (/tmp and /var on macOS). The boundary is the
// components below the home directory.
//
// Out of scope: another process changing a file or path between this check and
// the rename in Apply. That takes a hostile process running as the same user.
func PlanInstall(home string, skill []byte, force bool) (Plan, error) {
	skills := filepath.Join(home, ".claude", "skills")
	p := Plan{Path: filepath.Join(skills, "trvl", "SKILL.md"), LegacyPath: filepath.Join(skills, "trvl.md"), skill: skill}

	for i, dir := range []string{filepath.Join(home, ".claude"), skills, filepath.Dir(p.Path)} {
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			p.Action = ActionWrite // nothing below this point exists yet
			return p, nil
		}
		if err != nil {
			return p, fmt.Errorf("inspect %s: %w", dir, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return p.refuse(dir, "is a symbolic link"), nil
		}
		if !info.IsDir() {
			return p.refuse(dir, "is not a folder"), nil
		}
		if i == 1 { // .claude and skills are both real folders: only now look inside skills
			if _, err := os.Lstat(p.LegacyPath); err == nil {
				p.Legacy = p.LegacyPath
			}
		}
	}

	info, err := os.Lstat(p.Path)
	if errors.Is(err, fs.ErrNotExist) {
		p.Action = ActionWrite
		return p, nil
	}
	if err != nil {
		return p, fmt.Errorf("inspect %s: %w", p.Path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return p.refuse(p.Path, "is a symbolic link"), nil
	}
	if !info.Mode().IsRegular() {
		return p.refuse(p.Path, "is not a regular file"), nil
	}

	existing, err := os.ReadFile(p.Path)
	if err != nil {
		return p, fmt.Errorf("read %s: %w", p.Path, err)
	}
	switch {
	case bytes.Equal(existing, skill):
		p.Action = ActionUpToDate
	case force:
		p.Action = ActionReplace
	default:
		p.Action = ActionDiffers
	}
	return p, nil
}

func (p Plan) refuse(path, reason string) Plan {
	p.Action = ActionRefused
	p.Refusal = fmt.Sprintf("%s %s", path, reason)
	return p
}

// Apply performs the plan. Only ActionWrite and ActionReplace write anything;
// every other action returns nil without touching the disk. Missing folders are
// created here, after the path check passed.
//
// The file is written to a temp file in its own folder, synced, and renamed over
// the target, so a failure at any step leaves the previous file in place.
// Concurrent changes to the same file (a second install, another trvl version, an
// editor) are outside the guarantees: the last rename wins and there is no lock.
func (p Plan) Apply() error {
	if p.Action != ActionWrite && p.Action != ActionReplace {
		return nil
	}
	dir := filepath.Dir(p.Path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".SKILL.md.tmp-*")
	if err != nil {
		return fmt.Errorf("stage %s: %w", p.Path, err)
	}
	done := false
	defer func() {
		if !done {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(p.skill); err != nil {
		return fmt.Errorf("write %s: %w", tmp.Name(), err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("chmod %s: %w", tmp.Name(), err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", tmp.Name(), err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmp.Name(), err)
	}
	if err := os.Rename(tmp.Name(), p.Path); err != nil {
		return fmt.Errorf("install %s: %w", p.Path, err)
	}
	done = true
	return nil
}
