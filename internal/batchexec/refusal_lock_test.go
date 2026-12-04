package batchexec

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/filelock"
)

// lockRefusalDir now takes the shared internal/filelock lock (#919): it must
// still wait for another holder, end the wait on ctx, and do nothing for an
// empty directory.
func TestLockRefusalDirUsesSharedLock(t *testing.T) {
	if unlock, err := lockRefusalDir(context.Background(), ""); err != nil {
		t.Fatalf("empty dir: %v", err)
	} else {
		unlock()
	}

	dir := t.TempDir()
	holder, err := filelock.Lock(context.Background(), filepath.Join(dir, "google-refusal.lock"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := lockRefusalDir(ctx, dir); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("while held elsewhere: err = %v, want deadline exceeded", err)
	}
	holder()

	unlock, err := lockRefusalDir(context.Background(), dir)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	unlock()
}
