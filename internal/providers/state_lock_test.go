package providers

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/filelock"
)

const stateLockChildEnv = "TRVL_TEST_STATE_LOCK_CHILD"

// TestHelperStateLockWriter runs only as a child process of the tests below,
// so two real processes write one provider-state.json at once (#919).
func TestHelperStateLockWriter(t *testing.T) {
	spec := os.Getenv(stateLockChildEnv)
	if spec == "" {
		t.Skip("helper process only")
	}
	var job struct {
		Root, ID, Ready, Go string
		Count               int
	}
	if err := json.Unmarshal([]byte(spec), &job); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	// Health writes may skip the disk after healthLockWait; give this
	// contention test room so an exact count is a fair assertion on slow CI.
	healthLockWait = 30 * time.Second
	reg, err := newSourceRegistry(job.Root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	// Start barrier: both children hold their stale view before either writes.
	if err := os.WriteFile(job.Ready, nil, 0o600); err != nil {
		os.Exit(2)
	}
	for deadline := time.Now().Add(60 * time.Second); ; {
		if _, err := os.Stat(job.Go); err == nil {
			break
		}
		if time.Now().After(deadline) {
			os.Exit(3)
		}
		time.Sleep(5 * time.Millisecond)
	}
	for i := 0; i < job.Count; i++ {
		reg.MarkError(job.ID, "probe "+strconv.Itoa(i))
	}
	os.Exit(0)
}

func runStateWriters(t *testing.T, root string, ids []string, count int) sourceRegistryState {
	t.Helper()
	if testing.Short() {
		t.Skip("spawns two processes")
	}
	goFile := filepath.Join(root, "go")
	var cmds []*exec.Cmd
	var ready []string
	for i, id := range ids {
		r := filepath.Join(root, "ready"+strconv.Itoa(i))
		ready = append(ready, r)
		spec, _ := json.Marshal(map[string]any{"Root": root, "ID": id, "Count": count, "Ready": r, "Go": goFile})
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperStateLockWriter$", "-test.timeout=120s") // #nosec G204 -- re-executes this test binary
		cmd.Env = append(os.Environ(), stateLockChildEnv+"="+string(spec))
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { // never leave a child behind if the test stops early
			if cmd.ProcessState == nil {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}
		})
		cmds = append(cmds, cmd)
	}
	for _, r := range ready {
		for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			if _, err := os.Stat(r); err == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("helper never became ready")
			}
		}
	}
	if err := os.WriteFile(goFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("helper process: %v", err)
		}
	}
	return readState(t, root)
}

func readState(t *testing.T, root string) sourceRegistryState {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "provider-state.json")) // #nosec G304 -- test temp dir
	if err != nil {
		t.Fatal(err)
	}
	var state sourceRegistryState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestStateWritesAcrossProcessesDifferentProviders(t *testing.T) {
	root := t.TempDir()
	ids := []string{OfferedProvider, "openstreetmap-hotels"}
	state := runStateWriters(t, root, ids, 100)
	for _, id := range ids {
		if got := state.Providers[id].ErrorCount; got != 100 {
			t.Errorf("%s error_count = %d, want 100: the other process erased updates", id, got)
		}
	}
}

func TestStateWritesAcrossProcessesSameProvider(t *testing.T) {
	root := t.TempDir()
	state := runStateWriters(t, root, []string{OfferedProvider, OfferedProvider}, 100)
	if got := state.Providers[OfferedProvider].ErrorCount; got != 200 {
		t.Errorf("error_count = %d after 2×100 failures, want 200", got)
	}
}

func TestStaleHealthWriteKeepsNewerDisable(t *testing.T) {
	root := t.TempDir()
	setup, _ := newSourceRegistry(root)
	if err := setup.AnswerOffer(OfferedProvider, true); err != nil {
		t.Fatal(err)
	}
	server, _ := newSourceRegistry(root) // loads airbnb enabled
	terminal, _ := newSourceRegistry(root)
	if err := terminal.DisableAndDecline(OfferedProvider); err != nil {
		t.Fatal(err)
	}
	server.MarkError(OfferedProvider, "timeout")
	got := readState(t, root).Providers[OfferedProvider]
	if got.Enabled || got.Consent == nil || got.Consent.Granted {
		t.Fatalf("stale health write undid the disable: %+v", got)
	}
	if got.ErrorCount != 1 {
		t.Errorf("error_count = %d, want 1", got.ErrorCount)
	}
}

func TestStaleRegistryWriteKeepsOtherAnswer(t *testing.T) {
	root := t.TempDir()
	server, _ := newSourceRegistry(root)
	terminal, _ := newSourceRegistry(root)
	if err := terminal.AnswerOffer(OfferedProvider, true); err != nil {
		t.Fatal(err)
	}
	server.MarkSuccess("openstreetmap-hotels")
	got := readState(t, root).Providers[OfferedProvider]
	if !got.Enabled || got.Consent == nil || !got.Consent.Granted {
		t.Fatalf("unrelated write rolled back the answer: %+v", got)
	}
}

func TestLateAnswerAfterDisableStaysOff(t *testing.T) {
	root := t.TempDir()
	server, _ := newSourceRegistry(root) // offer pending here
	terminal, _ := newSourceRegistry(root)
	if err := terminal.DisableAndDecline(OfferedProvider); err != nil {
		t.Fatal(err)
	}
	if err := server.AnswerOffer(OfferedProvider, true); err != nil {
		t.Fatal(err)
	}
	if got := readState(t, root).Providers[OfferedProvider]; got.Enabled {
		t.Fatalf("late yes overrode a newer disable: %+v", got)
	}
}

func TestStateWriteKeepsUnknownProvider(t *testing.T) {
	root := t.TempDir()
	seed := `{"schema_version":1,"providers":{"future-provider":{"enabled":true,"error_count":7}}}`
	if err := os.WriteFile(filepath.Join(root, "provider-state.json"), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	reg.MarkSuccess(OfferedProvider)
	got, ok := readState(t, root).Providers["future-provider"]
	if !ok || !got.Enabled || got.ErrorCount != 7 {
		t.Fatalf("entry for a provider this binary does not ship was dropped or changed: %+v (present=%v)", got, ok)
	}
}

func TestStateWriteKeepsFieldsAndRefusesNewerFormat(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "provider-state.json")
	seed := `{"schema_version":1,"providers":{"airbnb":{"enabled":false,"future_field":"keep me","consent":{"granted":false,"timestamp":"2026-12-01T00:00:00Z","future_nested":"keep too"}}}}`
	if err := os.WriteFile(path, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	reg.MarkSuccess(OfferedProvider)
	data, _ := os.ReadFile(path) // #nosec G304 -- test temp dir
	var doc struct {
		Providers map[string]map[string]any `json:"providers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	rec := doc.Providers[OfferedProvider]
	if rec["last_success"] == nil {
		t.Fatalf("health write never reached the file: %s", data)
	}
	if rec["future_field"] != "keep me" {
		t.Fatalf("a field this binary does not know was dropped: %s", data)
	}
	if c, _ := rec["consent"].(map[string]any); c == nil || c["future_nested"] != "keep too" {
		t.Fatalf("a health write rewrote the consent record: %s", data)
	}

	newer := `{"schema_version":2,"providers":{}}`
	if err := os.WriteFile(path, []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reg.AnswerOffer(OfferedProvider, true); err == nil {
		t.Fatal("rewrote a state file from a newer format")
	}
	if got, _ := os.ReadFile(path); string(got) != newer { // #nosec G304 -- test temp dir
		t.Fatalf("newer-format file changed: %s", got)
	}
}

func TestStateWriteOddFiles(t *testing.T) {
	for name, tc := range map[string]struct {
		seed    string
		wantErr bool
	}{
		"bare null":           {`null`, false},
		"key in other case":   {`{"Schema_Version":2,"providers":{}}`, true},
		"record key in other": {`{"schema_version":1,"providers":{"airbnb":{"Enabled":true}}}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "provider-state.json")
			if err := os.WriteFile(path, []byte(tc.seed), 0o600); err != nil {
				t.Fatal(err)
			}
			reg, err := newSourceRegistry(root)
			if err != nil {
				t.Fatal(err)
			}
			err = reg.AnswerOffer(OfferedProvider, false)
			if (err != nil) != tc.wantErr {
				t.Fatalf("AnswerOffer error = %v, want error %v", err, tc.wantErr)
			}
			if tc.wantErr {
				if got, _ := os.ReadFile(path); string(got) != tc.seed { // #nosec G304 -- test temp dir
					t.Fatalf("refused file was changed: %s", got)
				}
			}
		})
	}
}

func TestExplicitWriteFailsWhenLockHeld(t *testing.T) {
	root := t.TempDir()
	reg, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	prevExplicit, prevHealth := explicitLockWait, healthLockWait
	explicitLockWait, healthLockWait = 50*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { explicitLockWait, healthLockWait = prevExplicit, prevHealth })

	unlock, err := filelock.Lock(context.Background(), filepath.Join(root, "provider-state.json.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()

	if err := reg.AnswerOffer(OfferedProvider, true); err == nil {
		t.Fatal("explicit write succeeded without the lock")
	}
	reg.MarkSuccess(OfferedProvider) // must return, not block or write
	if _, err := os.Stat(filepath.Join(root, "provider-state.json")); err == nil {
		t.Fatal("a write happened while another holder had the lock")
	}
}
