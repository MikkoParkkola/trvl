package batchexec

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fetchOnce asks a stub page server for one results page that answers page.
func fetchOnce(t *testing.T, page string) {
	t.Helper()
	answer := func(rw http.ResponseWriter, _ *http.Request) { _, _ = rw.Write([]byte(page)) }
	stub := httptest.NewServer(http.HandlerFunc(answer))
	defer stub.Close()
	client := NewTestClient(stub.URL)
	client.refusalDir = t.TempDir()
	_, _ = client.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=save")
}

// TRVL_SAVE_RESPONSES set: the response body lands in that directory as one
// owner-only file named like the -v log's url hash; nothing else is written.
func TestSaveResponsesWritesTheBody(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(saveResponsesEnv, dir)
	fetchOnce(t, "<html>page bytes</html>")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries %v err %v, want exactly one", entries, err)
	}
	name := entries[0].Name()
	saved, _ := os.ReadFile(filepath.Join(dir, name))
	if string(saved) != "<html>page bytes</html>" || !strings.HasSuffix(name, ".body") {
		t.Fatalf("file %s holds %q", name, saved)
	}
	if info, _ := entries[0].Info(); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, want 0600", info.Mode().Perm())
	}
}

// Unset, nothing is written; set to a directory that does not exist, trvl
// does not create it and the fetch still completes.
func TestSaveResponsesOffOrMissingDirWritesNothing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(saveResponsesEnv, "")
	t.Chdir(dir)
	fetchOnce(t, "<html>x</html>")
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("switch off, yet %d files were written", len(entries))
	}
	missing := filepath.Join(dir, "absent")
	t.Setenv(saveResponsesEnv, missing)
	fetchOnce(t, "<html>x</html>")
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("the save directory was created: %v", err)
	}
}
