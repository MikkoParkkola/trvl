package testoffline

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

// The guard refuses a lookup of an outside host before any socket opens and
// names the test that made it. The resolver is asked directly, so no proxy
// setting can route this test anywhere.
func TestGuardRefusesOutsideHostsAndNamesTheTest(t *testing.T) {
	install()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if addrs, err := net.DefaultResolver.LookupHost(ctx, "offline-guard-check.example"); err == nil {
		t.Fatalf("lookup of an outside host succeeded under the guard: %v", addrs)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits == 0 || !tests["TestGuardRefusesOutsideHostsAndNamesTheTest"] {
		t.Fatalf("guard recorded %d hits, tests %v; want this test named", hits, tests)
	}
	hits, tests = 0, map[string]bool{} // this refusal was the point
}

// runFunc is a test main whose Run is a function.
type runFunc func() int

func (f runFunc) Run() int { return f() }

// With a live opt-in set, GuardMain leaves the resolver alone, so the opted-in
// live tests can reach their providers; without one it installs the guard.
func TestGuardMainStandsAsideForLiveOptIn(t *testing.T) {
	saved := net.DefaultResolver
	t.Cleanup(func() { net.DefaultResolver = saved })
	for _, c := range []struct {
		probes  string
		guarded bool
	}{{"1", false}, {"", true}} {
		t.Setenv("TRVL_TEST_LIVE_PROBES", c.probes)
		t.Setenv("TRVL_TEST_LIVE_INTEGRATIONS", "")
		plain := &net.Resolver{}
		net.DefaultResolver = plain
		var during *net.Resolver
		GuardMain(runFunc(func() int { during = net.DefaultResolver; return 0 }))
		if (during != plain) != c.guarded {
			t.Errorf("probes=%q: guard installed = %v, want %v", c.probes, during != plain, c.guarded)
		}
	}
}

// A dial the offline check refused (netguard.NoteOfflineRefusal) fails the run
// even when the test that caused it handled the error and passed.
func TestGuardMainFailsARunWithARefusedDial(t *testing.T) {
	saved := net.DefaultResolver
	t.Cleanup(func() { net.DefaultResolver = saved })
	if code := GuardMain(runFunc(func() int { netguard.NoteOfflineRefusal(); return 0 })); code == 0 {
		t.Error("GuardMain passed a run in which a dial was refused")
	}
	if code := GuardMain(runFunc(func() int { return 0 })); code != 0 {
		t.Errorf("GuardMain failed a clean run: %d", code)
	}
}
