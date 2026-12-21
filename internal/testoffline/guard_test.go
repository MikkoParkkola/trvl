package testoffline

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// The guard refuses a request to an outside host before any socket opens and
// names the test that made it. The refusal happens in the resolver, so this
// test sends nothing.
func TestGuardRefusesOutsideHostsAndNamesTheTest(t *testing.T) {
	install()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://offline-guard-check.example/", nil)
	if resp, err := http.DefaultClient.Do(req); err == nil {
		_ = resp.Body.Close()
		t.Fatal("request to an outside host succeeded under the guard")
	}
	mu.Lock()
	defer mu.Unlock()
	if hits == 0 || !tests["TestGuardRefusesOutsideHostsAndNamesTheTest"] {
		t.Fatalf("guard recorded %d hits, tests %v; want this test named", hits, tests)
	}
	hits, tests = 0, map[string]bool{} // this refusal was the point
}
