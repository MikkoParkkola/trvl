package telemetry

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestInstallIDCreationIsSerializedAcrossCallers(t *testing.T) {
	dir := t.TempDir()
	ids := make([]string, 24)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids[i], _ = installID(dir)
		}()
	}
	wg.Wait()

	for i, id := range ids {
		if !machineIDOK(id) {
			t.Fatalf("caller %d got %q, want a 32-character hex id", i, id)
		}
		if id != ids[0] {
			t.Fatalf("callers recorded under different ids: %q and %q", ids[0], id)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, installIDFile))
	if err != nil {
		t.Fatalf("read the stored id: %v", err)
	}
	if got := strings.TrimSpace(string(data)); got != ids[0] {
		t.Fatalf("the file holds %q, but callers used %q", got, ids[0])
	}
}
