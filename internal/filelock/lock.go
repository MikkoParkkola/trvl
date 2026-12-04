// Package filelock takes an exclusive advisory lock on a file shared by
// several trvl processes: flock on Unix, LockFileEx on Windows, and no lock
// elsewhere (callers keep their in-process mutex).
package filelock

import (
	"context"
	"os"
	"path/filepath"
	"time"
)

const poll = 10 * time.Millisecond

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
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		locked, err := tryLockFile(f)
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		if locked {
			return func() {
				unlockFile(f)
				_ = f.Close()
			}, nil
		}
		t.Reset(poll)
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}
