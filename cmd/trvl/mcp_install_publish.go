package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Seams for tests of the config and backup publishing (MIK-11425). Each injected
// operation is one package-level function variable; production never reassigns them.
var (
	// stageWrite writes the bytes of a staged file.
	stageWrite = func(w io.Writer, data []byte) error {
		_, err := w.Write(data)
		return err
	}
	// renameFile publishes a staged file onto an existing destination.
	renameFile = os.Rename
	// afterStage runs once both files are staged, before the config is re-read and
	// before anything is published.
	afterStage = func() {}
	// beforePublish runs immediately before each destination is published, with
	// that destination's path.
	beforePublish = func(string) {}
	// afterValidate runs right after the config destination was validated, before
	// the config is read.
	afterValidate = func() {}
	// removeFile removes a staged file.
	removeFile = os.Remove
)

// destination is a validated install target: where it will be published (symlinks
// resolved once), whether a regular file is already there, and its permission bits.
type destination struct {
	path   string
	exists bool
	mode   os.FileMode
}

func refuse(err error) error { return &configPlanError{err: err, collision: true} }

// sameAsSkill is the tail of the refusal shown when a destination is a skill file.
const sameAsSkill = "is the same file as the skill file"

// validateDestination accepts only a name that is absent, or a regular file (after
// resolving a symlink once). Everything else is refused with a typed error before
// anything is read or written: a dangling link, a directory, a FIFO or device, a
// lookup error other than "does not exist", and a file that is one of the protected
// ones. Dry run and real run both call it, so they refuse the same way.
func validateDestination(path string, protect []string) (destination, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return destination{path: path}, nil
	}
	if err != nil {
		return destination{}, &configPlanError{err: fmt.Errorf("check %s: %w", path, err)}
	}
	resolved := path
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err = filepath.EvalSymlinks(path)
		if err != nil {
			return destination{}, refuse(fmt.Errorf("refusing to create %s: %w", path, fs.ErrExist))
		}
		if info, err = os.Lstat(resolved); err != nil {
			return destination{}, refuse(fmt.Errorf("refusing to create %s: %w", path, fs.ErrExist))
		}
	}
	if !info.Mode().IsRegular() {
		return destination{}, refuse(fmt.Errorf("refusing to write %s: not a regular file", path))
	}
	for i := range protect {
		if sameFile(resolved, protect[i]) {
			return destination{}, refuse(fmt.Errorf("refusing to write %s: it %s %s", path, sameAsSkill, protect[i]))
		}
	}
	return destination{path: resolved, exists: true, mode: info.Mode().Perm()}, nil
}

// validateBackup validates the backup destination: the same rules as any
// destination, and it must not be the config it is a copy of.
func validateBackup(path string, cfg destination, protect []string) (destination, error) {
	d, err := validateDestination(path, protect)
	if err != nil {
		return destination{}, err
	}
	if d.exists && sameFile(d.path, cfg.path) {
		return destination{}, refuse(fmt.Errorf("refusing to write %s: it is the same file as the config %s", path, cfg.path))
	}
	return d, nil
}

// stageFile writes data to an owner-only temporary file beside dest. The file is
// synced and closed with every error checked; on any failure it is removed.
func stageFile(dest destination, data []byte) (string, error) {
	// #nosec G304 -- the folder and name come from a validated client config location.
	f, err := os.CreateTemp(filepath.Dir(dest.path), "."+filepath.Base(dest.path)+".tmp-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if err := stageWrite(f, data); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	return name, nil
}

// publishStaged puts a staged file at dest and never leaves the staged file behind.
// An existing destination is replaced by rename (the staged file first takes mode).
// An absent destination is published with a hard link, which fails if anything has
// appeared at the name since validation: a file another process just created is
// never replaced, and the final name only ever shows complete content.
func publishStaged(dest destination, staged string, mode os.FileMode) error {
	if dest.exists {
		if err := os.Chmod(staged, mode); err != nil {
			_ = os.Remove(staged)
			return err
		}
		if err := renameFile(staged, dest.path); err != nil {
			_ = os.Remove(staged)
			return err
		}
		return nil
	}
	err := os.Link(staged, dest.path)
	_ = os.Remove(staged)
	if errors.Is(err, fs.ErrExist) {
		return refuse(fmt.Errorf("refusing to create %s: %w", dest.path, err))
	}
	return err
}

// publishFiles publishes the backup (when bak is not nil) and then the config. Both
// are staged first; the config is re-read and compared with original, and a change
// aborts before anything is published, so an aborted install touches neither file.
// A backup is always 0600; an existing config keeps its mode, a new one is 0600.
func publishFiles(cfg destination, cfgData, original []byte, bak *destination, bakData []byte) error {
	var stagedBak, stagedCfg string
	discard := func() {
		if stagedBak != "" {
			_ = os.Remove(stagedBak)
		}
		if stagedCfg != "" {
			_ = os.Remove(stagedCfg)
		}
	}
	var err error
	// A file the user cannot write to is not replaced behind their back: replacing
	// by rename would sidestep the read-only protection that writing in place honours.
	for _, d := range []*destination{&cfg, bak} {
		if d == nil || !d.exists {
			continue
		}
		// #nosec G304 -- the path comes from a validated client config location.
		f, openErr := os.OpenFile(d.path, os.O_WRONLY, 0)
		if openErr != nil {
			return fmt.Errorf("write %s: %w", d.path, openErr)
		}
		_ = f.Close()
	}
	if bak != nil {
		if stagedBak, err = stageFile(*bak, bakData); err != nil {
			return fmt.Errorf("stage backup %s: %w", bak.path, err)
		}
	}
	if stagedCfg, err = stageFile(cfg, cfgData); err != nil {
		discard()
		return fmt.Errorf("stage config %s: %w", cfg.path, err)
	}
	afterStage()
	if cfg.exists {
		// #nosec G304 -- the path comes from a validated client config location.
		cur, readErr := os.ReadFile(cfg.path)
		if readErr != nil || !bytes.Equal(cur, original) {
			discard()
			return &configPlanError{err: fmt.Errorf("config %s changed while installing; run again", cfg.path)}
		}
	}
	if bak != nil {
		beforePublish(bak.path)
		if err := publishStaged(*bak, stagedBak, 0o600); err != nil {
			_ = os.Remove(stagedCfg)
			return fmt.Errorf("write backup %s: %w", bak.path, err)
		}
	}
	mode := os.FileMode(0o600)
	if cfg.exists {
		mode = cfg.mode
	}
	beforePublish(cfg.path)
	if err := publishStaged(cfg, stagedCfg, mode); err != nil {
		if bak != nil {
			return fmt.Errorf("write config %s: %w (the backup %s holds the unchanged config)", cfg.path, err, bak.path)
		}
		return fmt.Errorf("write config %s: %w", cfg.path, err)
	}
	return nil
}
