package telemetry

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMachineIDRepairsACorruptFileByRename pins the decision recorded in
// machineID: when the id file is corrupt the hard link cannot replace it, the
// fallback renames a fresh id into place, and the id reported is the one on
// disk, which the next run reads back unchanged.
func TestMachineIDRepairsACorruptFileByRename(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".revaluator")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	path := filepath.Join(dir, "machine-id")
	if err := os.WriteFile(path, []byte("not-a-machine-id"), 0o600); err != nil {
		t.Fatalf("write corrupt id: %v", err)
	}

	id := machineID(home)
	if !machineIDOK(id) {
		t.Fatalf("repair reported %q, want a 32-character hex id", id)
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read repaired id: %v", err)
	}
	if string(onDisk) != id {
		t.Fatalf("reported %q but the file holds %q", id, onDisk)
	}
	if again := machineID(home); again != id {
		t.Fatalf("next run reported %q, want the repaired %q", again, id)
	}
}
