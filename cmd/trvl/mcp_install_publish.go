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

// destination is a validated install target: the name it was asked for, where it
// will be published (symlinks resolved once), whether a regular file is already
// there, and that file's permission bits.
type destination struct {
	requested string
	path      string
	exists    bool
	mode      os.FileMode
	info      os.FileInfo // the resolved file, for an identity comparison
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
		return destination{requested: path, path: path}, nil
	}
	if err != nil {
		return destination{}, &configPlanError{err: fmt.Errorf("check %s: %w", path, err)}
	}
	resolved := path
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err = filepath.EvalSymlinks(path)
		if err == nil {
			info, err = os.Lstat(resolved)
		}
		if errors.Is(err, fs.ErrNotExist) {
			// A link to nothing: the name is taken.
			return destination{}, refuse(fmt.Errorf("refusing to create %s: %w", path, fs.ErrExist))
		}
		if err != nil {
			// Any other failure (a permission denial, say) is reported as itself.
			return destination{}, refuse(fmt.Errorf("refusing to write %s: cannot resolve the link: %w", path, err))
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
	return destination{requested: path, path: resolved, exists: true, mode: info.Mode().Perm(), info: info}, nil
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

// removeStaged removes a staged file; a failure names the file. A file that is
// already gone (renamed into place) is not a failure.
func removeStaged(path string) error {
	if path == "" {
		return nil
	}
	if err := removeFile(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove staged file %s: %w", path, err)
	}
	return nil
}

// stageFile writes data to an owner-only temporary file beside dest. The file takes
// its final mode through the open handle, is synced and closed with every error
// checked; on any failure it is removed, and a failed removal is reported with the
// file's path.
func stageFile(dest destination, data []byte, mode os.FileMode) (string, error) {
	// The name is a short fixed prefix: it must not reveal which file is being replaced.
	// #nosec G304 -- the folder comes from a validated client config location.
	f, err := os.CreateTemp(filepath.Dir(dest.path), ".trvl-tmp-*")
	if err != nil {
		return "", err
	}
	name := f.Name()
	fail := func(err error) (string, error) {
		_ = f.Close()
		return "", errors.Join(err, removeStaged(name))
	}
	if err := stageWrite(f, data); err != nil {
		return fail(err)
	}
	if err := f.Chmod(mode); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		return "", errors.Join(err, removeStaged(name))
	}
	return name, nil
}

// publishStaged puts a staged file, which already has its final mode, at dest. An
// existing destination is replaced by rename. An absent destination is published
// with a hard link, which fails if anything has appeared at the name since
// validation: a file another process just created is never replaced, and the final
// name only ever shows complete content. Removing the staged file afterwards is the
// caller's job.
func publishStaged(dest destination, staged string) error {
	if dest.exists {
		return renameFile(staged, dest.path)
	}
	err := os.Link(staged, dest.path)
	if errors.Is(err, fs.ErrExist) {
		return refuse(fmt.Errorf("refusing to create %s: %w", dest.path, err))
	}
	return err
}

// stillSame reports whether a destination still resolves the way validation saw it:
// the same resolved path, the same file (identity) and the same mode. An absent
// destination has nothing to compare; publishing refuses if something appeared.
func stillSame(d destination) bool {
	if !d.exists {
		return true
	}
	again, err := validateDestination(d.requested, nil)
	return err == nil && again.exists && again.path == d.path && again.mode == d.mode && os.SameFile(d.info, again.info)
}

// unchanged reports whether the config still looks the way validation and the first
// read saw it: the same bytes, and the same resolved file and mode.
func unchanged(cfg destination, original []byte) bool {
	// #nosec G304 -- the path comes from a validated client config location.
	cur, err := os.ReadFile(cfg.path)
	return err == nil && bytes.Equal(cur, original) && stillSame(cfg)
}

// publishFiles publishes the backup (when bak is not nil) and then the config.
//
// Commit point: both files are staged first, and the config is re-checked (see
// unchanged). Any abort before the backup is published touches neither file. If the
// config publish fails after the backup was published, the backup holds the
// pre-install config bytes. A backup is always 0600; an existing config keeps its
// mode, a new one is 0600.
//
// warnings lists staged files that could not be removed after a successful publish.
func publishFiles(cfg destination, cfgData, original []byte, bak *destination, bakData []byte) (warnings []string, err error) {
	var stagedBak, stagedCfg string
	discard := func(err error) error {
		return errors.Join(err, removeStaged(stagedBak), removeStaged(stagedCfg))
	}
	// A file the user cannot write to is not replaced behind their back: replacing
	// by rename would sidestep the read-only protection that writing in place honours.
	for _, d := range []*destination{&cfg, bak} {
		if d == nil || !d.exists {
			continue
		}
		// #nosec G304 -- the path comes from a validated client config location.
		f, openErr := os.OpenFile(d.path, os.O_WRONLY, 0)
		if openErr != nil {
			return nil, fmt.Errorf("write %s: %w", d.path, openErr)
		}
		_ = f.Close()
	}
	cfgMode := os.FileMode(0o600)
	if cfg.exists {
		cfgMode = cfg.mode
	}
	if bak != nil {
		if stagedBak, err = stageFile(*bak, bakData, 0o600); err != nil {
			return nil, fmt.Errorf("stage backup %s: %w", bak.path, err)
		}
	}
	if stagedCfg, err = stageFile(cfg, cfgData, cfgMode); err != nil {
		return nil, discard(fmt.Errorf("stage config %s: %w", cfg.path, err))
	}
	afterStage()
	if (cfg.exists && !unchanged(cfg, original)) || (bak != nil && !stillSame(*bak)) {
		return nil, discard(&configPlanError{err: fmt.Errorf("config %s or its backup changed while installing; run again", cfg.path)})
	}
	if bak != nil {
		beforePublish(bak.path)
		if err := publishStaged(*bak, stagedBak); err != nil {
			return nil, discard(fmt.Errorf("write backup %s: %w", bak.path, err))
		}
		if rmErr := removeStaged(stagedBak); rmErr != nil {
			warnings = append(warnings, rmErr.Error())
		}
		stagedBak = ""
	}
	beforePublish(cfg.path)
	if err := publishStaged(cfg, stagedCfg); err != nil {
		err = fmt.Errorf("write config %s: %w", cfg.path, err)
		if bak != nil {
			err = fmt.Errorf("%w (the backup %s holds the unchanged config)", err, bak.path)
		}
		// A backup cleanup warning is not lost when the config publish fails.
		for _, w := range warnings {
			err = errors.Join(err, errors.New(w))
		}
		return nil, discard(err)
	}
	if rmErr := removeStaged(stagedCfg); rmErr != nil {
		warnings = append(warnings, rmErr.Error())
	}
	return warnings, nil
}
