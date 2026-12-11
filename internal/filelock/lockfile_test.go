package filelock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// openLockFile opens a fresh lock file the caller owns.
func openLockFile(t *testing.T) (*os.File, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "x.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	return f, path
}

// stillOpen fails the test unless f was left open by LockFile and the caller
// can close it exactly once.
func stillOpen(t *testing.T, f *os.File, when string) {
	t.Helper()
	if _, err := f.Stat(); err != nil {
		t.Fatalf("%s: LockFile closed the caller's file: %v", when, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("%s: the caller's single close failed: %v", when, err)
	}
}

// LockFile never closes f: not on success (release only unlocks), not when ctx
// is already done, and not when the wait for a held lock runs out.
func TestLockFileNeverClosesTheCallersFile(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		f, _ := openLockFile(t)
		release, err := LockFile(context.Background(), f)
		if errors.Is(err, ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		release()
		stillOpen(t, f, "after release")
	})
	t.Run("cancelled before the first try", func(t *testing.T) {
		f, _ := openLockFile(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := LockFile(ctx, f); err == nil {
			t.Fatal("LockFile with a done context succeeded")
		}
		stillOpen(t, f, "after a cancelled LockFile")
	})
	t.Run("timed out on a held lock", func(t *testing.T) {
		f, path := openLockFile(t)
		unlock, err := Lock(context.Background(), path)
		if errors.Is(err, ErrUnsupported) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		if _, err := LockFile(ctx, f); err == nil {
			t.Fatal("LockFile took a lock another holder has")
		}
		stillOpen(t, f, "after a timed-out LockFile")
	})
}
