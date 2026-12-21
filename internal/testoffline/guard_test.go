package testoffline

import (
	"context"
	"net"
	"testing"
	"time"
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
