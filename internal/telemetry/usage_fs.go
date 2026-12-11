package telemetry

// The usage file-access model (pr966-r2-design.md sections 2, 6, 7): every
// usage file operation goes through one verified *os.Root on the usage
// directory, and every read through readChecked. Defends against other local
// users and accidents between trvl processes; a process running as the same
// user is out of model.

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/filelock"
)

// errInvalid marks a telemetry file that is not ours to trust: not a regular
// file, too large, linked elsewhere, swapped between check and open, or (for
// usage files) open to other users. Any other read error is transient and
// leaves the file alone.
var errInvalid = errors.New("telemetry: not a private regular file of ours")

// usageTempPrefix names writeAtomic's temporary files.
const usageTempPrefix = ".tmp-telemetry-"

// pinFileID fixes which file fi describes at the moment it was observed. On
// Windows an Lstat result holds only the path: os.SameFile loads the volume and
// file index lazily, by path, on first use (os/types_windows.go loadFileId), so
// an Lstat compared after the path was replaced would describe the new file.
// Comparing fi with itself loads and caches the identity now. Elsewhere it is a
// no-op.
func pinFileID(fi os.FileInfo) os.FileInfo {
	if fi != nil {
		os.SameFile(fi, fi)
	}
	return fi
}

// openUsageRoot opens dir as a verified root. Its parent (~/.trvl) is created
// 0700 if missing, resolved once through any symlink, and must be a directory
// this user owns that no one else can write. dir itself is created 0700 if
// missing (another process creating it first is fine) and must be a real
// directory, owned, with no group or other access. Nil means skip usage.
func openUsageRoot(dir string) *os.Root {
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return nil
	}
	parentPath, err := filepath.EvalSymlinks(filepath.Dir(dir))
	if err != nil {
		return nil
	}
	parentInfo, err := os.Lstat(parentPath)
	if err != nil || !parentInfo.IsDir() || !ownedPrivate(parentInfo, 0o022) {
		return nil
	}
	pinFileID(parentInfo)
	parent, err := os.OpenRoot(parentPath)
	if err != nil {
		return nil
	}
	defer func() { _ = parent.Close() }()
	if self, err := parent.Stat("."); err != nil || !os.SameFile(self, parentInfo) {
		return nil
	}
	name := filepath.Base(dir)
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		if err := parent.Mkdir(name, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil
		}
		info, err = parent.Lstat(name)
	}
	if err != nil || !info.IsDir() || !ownedPrivate(info, 0o077) {
		return nil
	}
	pinFileID(info)
	root, err := parent.OpenRoot(name)
	if err != nil {
		return nil
	}
	if self, err := root.Stat("."); err != nil || !os.SameFile(self, info) {
		_ = root.Close()
		return nil
	}
	return root
}

// readChecked reads a small usage file: it must be a regular file of at most
// limit bytes with one link, owned and private, and the opened file must be
// the checked one. The open cannot block on a FIFO swapped in after the check.
func readChecked(root *os.Root, name string, limit int64) ([]byte, error) {
	if hook := testHookReadState; hook != nil {
		if err := hook(filepath.Join(root.Name(), name)); err != nil {
			return nil, err
		}
	}
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	pinFileID(info)
	if !info.Mode().IsRegular() || info.Size() > limit || !ownedPrivate(info, 0o077) {
		return nil, errInvalid
	}
	if hook := testHookAfterLstat; hook != nil {
		hook(filepath.Join(root.Name(), name))
	}
	f, err := root.OpenFile(name, os.O_RDONLY|openNonblock, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errInvalid
	}
	if links, ok := linkCount(f, info); !ok || links != 1 {
		return nil, errInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errInvalid
	}
	return data, nil
}

// writeAtomic replaces name with data: a private temp file, synced, renamed
// over name. The temp is removed on every failure.
func writeAtomic(root *os.Root, name string, data []byte) error {
	suffix, err := randomHex(8)
	if err != nil {
		return err
	}
	tmp := usageTempPrefix + suffix
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		_ = root.Remove(tmp)
		return err
	}
	if err := root.Rename(tmp, name); err != nil {
		_ = root.Remove(tmp)
		return err
	}
	return nil
}

// syncDir makes a rename in root durable where the platform allows it; it is
// used only for rare renames (claims, the last-send stamp), never per call.
func syncDir(root *os.Root) {
	if d, err := root.Open("."); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// sweepTemps removes writeAtomic temps older than an hour, left by a crash.
func sweepTemps(root *os.Root, names []string, now time.Time) {
	for _, name := range names {
		if !strings.HasPrefix(name, usageTempPrefix) {
			continue
		}
		if info, err := root.Lstat(name); err == nil && now.Sub(info.ModTime()) > time.Hour {
			_ = root.Remove(name)
		}
	}
}

// lockIn takes the exclusive lock file name in root. The opened file must be
// the one the name showed (if any), and after the lock is taken the name must
// still be that file; otherwise the lock guards nothing and lockIn fails.
func lockIn(ctx context.Context, root *os.Root, name string) (unlock func(), err error) {
	before, err := root.Lstat(name)
	pinFileID(before)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		before = nil
	case err != nil:
		return nil, err
	case !before.Mode().IsRegular():
		return nil, errInvalid
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_RDWR|openNonblock, 0o600)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || (before != nil && !os.SameFile(before, opened)) {
		_ = f.Close()
		return nil, errInvalid
	}
	release, err := filelock.LockFile(ctx, f)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if hook := testHookAfterLock; hook != nil {
		hook(filepath.Join(root.Name(), name))
	}
	if after, err := root.Lstat(name); err != nil || !os.SameFile(after, opened) {
		release()
		_ = f.Close()
		return nil, errInvalid
	}
	return func() {
		release()
		_ = f.Close()
	}, nil
}
