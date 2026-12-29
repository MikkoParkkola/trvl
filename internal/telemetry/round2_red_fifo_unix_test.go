//go:build unix

package telemetry

import (
	"context"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// G7: a FIFO swapped in between a snapshot's Lstat and its open must not block
// the sender.
func TestRED_UsageReaderDoesNotBlockOnASwappedFIFO(t *testing.T) {
	r, _, dir := testUsageRecorder(t)
	seedSnapshot(t, dir, "2026-12-09", "aaaaaaaaaaaaaaaa", testInstallID, map[string]usageCount{"search_flights": {Calls: 1}})
	fifos := make(chan string, 1)
	swapped := false
	testHookAfterLstat = func(p string) {
		if !strings.Contains(p, ".upload-") || swapped {
			return
		}
		swapped = true
		_ = os.Remove(p)
		if err := syscall.Mkfifo(p, 0o600); err == nil {
			fifos <- p
		}
	}
	t.Cleanup(func() { testHookAfterLstat = nil })
	c := newUsageCollector(t)

	done := make(chan struct{})
	go func() {
		_ = r.Send(context.Background(), c.srv.URL, c.srv.Client())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		// Free the blocked reader so the goroutine ends: a writer opening the
		// FIFO lets its blocked open return.
		select {
		case fifo := <-fifos:
			if w, err := os.OpenFile(fifo, os.O_WRONLY, 0); err == nil {
				_ = w.Close()
			}
		default:
		}
		<-done
		t.Fatal("the sender blocked opening a FIFO swapped in after its Lstat")
	}
}
