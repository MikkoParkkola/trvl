package batchexec

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fetchOnce asks a stub page server for one results page that answers page,
// and returns what the fetch returned: its body and error text.
func fetchOnce(t *testing.T, page string) string {
	t.Helper()
	answer := func(rw http.ResponseWriter, _ *http.Request) { _, _ = rw.Write([]byte(page)) }
	stub := httptest.NewServer(http.HandlerFunc(answer))
	defer stub.Close()
	client := NewTestClient(stub.URL)
	client.refusalDir = t.TempDir()
	got, err := client.FetchFlightsPage(context.Background(), FlightsPageURL+"?tfs=save")
	return fmt.Sprintf("%q %v", got.Body, err)
}

// TRVL_SAVE_RESPONSES set: the response body lands in that directory as one
// owner-only file named like the -v log's url hash; nothing else is written.
func TestSaveResponsesWritesTheBody(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the switch saves nothing on Windows; see TestSaveResponsesOffOnWindows")
	}
	dir := ownerOnlyDir(t)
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
	off := fetchOnce(t, "<html>x</html>")
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("switch off, yet %d files were written", len(entries))
	}
	missing := filepath.Join(dir, "absent")
	t.Setenv(saveResponsesEnv, missing)
	if got := fetchOnce(t, "<html>x</html>"); got != off {
		t.Fatalf("a failed save changed the fetch: %s, want %s", got, off)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("the save directory was created: %v", err)
	}
}

// On Windows a 0600 mode is not owner-only, so the switch saves nothing.
func TestSaveResponsesOffOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	dir := t.TempDir()
	t.Setenv(saveResponsesEnv, dir)
	fetchOnce(t, "<html>x</html>")
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("%d files saved on Windows", len(entries))
	}
}

// A name already taken gets a numbered suffix instead of being overwritten,
// and bytes cut short are marked partial.
func TestSaveResponsesNeverOverwritesAndMarksPartial(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the switch saves nothing on Windows")
	}
	dir := ownerOnlyDir(t)
	for _, b := range []string{"first", "second"} {
		if err := writeInside(dir, "same", ".body", []byte(b)); err != nil {
			t.Fatal(err)
		}
	}
	first, _ := os.ReadFile(filepath.Join(dir, "same.body"))
	second, _ := os.ReadFile(filepath.Join(dir, "same-1.body"))
	if string(first) != "first" || string(second) != "second" {
		t.Fatalf("got %q and %q, want first and second", first, second)
	}
	t.Setenv(saveResponsesEnv, dir)
	saveResponse("https://www.google.com/travel/flights?tfs=x", []byte("cut"), true)
	parts, _ := filepath.Glob(filepath.Join(dir, "*.partial.body"))
	if len(parts) != 1 {
		t.Fatalf("partial files %v, want one", parts)
	}
	if staged, _ := filepath.Glob(filepath.Join(dir, ".*.staging")); len(staged) != 0 {
		t.Fatalf("staging files left: %v", staged)
	}
}

// A directory others can open is refused: a file's 0600 does not keep out
// what the directory grants.
func TestSaveResponsesRefusesASharedDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the switch saves nothing on Windows")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeInside(dir, "x", ".body", []byte("b")); err == nil {
		t.Fatal("a group- and world-readable directory was accepted")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("%d files written into a shared directory", len(entries))
	}
}

// ownerOnlyDir is a temporary directory only its owner can open.
func ownerOnlyDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}
