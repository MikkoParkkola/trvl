//go:build !windows

package cookienotice

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// MIK-11522 FU.2: a FIFO at the record path must not block the reader (opening
// one for reading waits for a writer). Announce returns, prints its notice,
// and leaves the FIFO in place.
func TestAFifoAtTheRecordPathDoesNotBlockTheNotice(t *testing.T) {
	rec, dir := useTemp(t)
	fifo := filepath.Join(dir, fileName)
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("cannot create a FIFO here: %v", err)
	}
	done := make(chan struct{})
	// If Announce blocks on the open, opening the other end lets it finish; the
	// test waits for it before the shared notice state is restored.
	t.Cleanup(func() {
		if f, err := os.OpenFile(fifo, os.O_RDWR, 0); err == nil {
			defer func() { _ = f.Close() }()
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})

	go func() {
		Announce("fifo-site.test")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Announce blocked on a FIFO at the record path")
	}
	if n := len(rec.notices()); n != 1 {
		t.Fatalf("got %d notices, want 1", n)
	}
	info, err := os.Lstat(fifo)
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("the FIFO was replaced: %v, %v", info, err)
	}
}
