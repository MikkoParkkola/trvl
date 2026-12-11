// Package filelock takes an exclusive advisory lock on a file shared by
// several trvl processes: flock on Unix, LockFileEx on Windows. Elsewhere Lock
// returns ErrUnsupported and the caller decides whether to go on unguarded.
package filelock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

const poll = 10 * time.Millisecond

// ErrUnsupported is returned where no inter-process file lock exists, so a
// caller that needs exclusion can fail closed.
var ErrUnsupported = errors.New("filelock: no inter-process file lock on this platform")

// Lock takes an exclusive lock on path, creating the file and its directory
// (owner-only) if needed, and polls until it is free or ctx ends. The lock is
// per open file, so a second Lock on the same path waits even in the same
// process: never nest two Lock calls on one path.
func Lock(ctx context.Context, path string) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- callers pass a fixed lock name under their own state directory
	if err != nil {
		return nil, err
	}
	release, err := LockFile(ctx, f)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		release()
		_ = f.Close()
	}, nil
}

// LockFile takes an exclusive lock on the open file f, polling until it is
// free or ctx ends. Ownership: LockFile never closes f, on success or on any
// failure; the caller opened f and closes it exactly once, after calling the
// returned release (which only releases the lock).
func LockFile(ctx context.Context, f *os.File) (release func(), err error) {
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		locked, err := tryLockFile(f)
		if err != nil {
			return nil, err
		}
		if locked {
			return func() { unlockFile(f) }, nil
		}
		t.Reset(poll)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}
