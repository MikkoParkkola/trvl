// Package testoffline keeps a package's default tests off the network.
//
// TEST-ONLY HELPER: call GuardMain from a TestMain, nowhere else
// (scripts/ci/check-test-only-helpers.sh).
//
// The CI offline-tests job cuts the network from outside; a developer machine
// has no such cut, and on 2026-12-21 a date test sent two live requests to
// Google from one (MIK-11523). GuardMain replaces the process resolver with one that
// refuses every lookup, so a test that dials a host name fails here instead,
// whatever HTTP client or transport it uses. Loopback addresses and host-file
// names (httptest servers, localhost) need no lookup and still work. A dial
// to a literal outside IP address is not caught; the CI job still catches it.
package testoffline

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

var (
	mu    sync.Mutex
	tests = map[string]bool{}
	hits  int
)

// testFrame finds test functions in a goroutine dump: the test that started a
// lookup is blocked inside it, on its own goroutine.
var testFrame = regexp.MustCompile(`\.(Test[A-Za-z0-9_]+)(\.func[0-9.]+)?\(`)

// GuardMain installs the guard, runs the tests and fails the binary when any
// test tried to reach the network, naming the tests that were running.
func GuardMain(m interface{ Run() int }) int {
	if !netguard.LiveTestsAllowed() { // a live opt-in lets the opted-in tests reach their providers
		install()
	}
	code := m.Run()
	if n := netguard.TakeOfflineRefusals(); n > 0 { // dials refused by the offline check (internal/batchexec)
		fmt.Fprintf(os.Stderr, "testoffline: %d dials to outside hosts refused by the batchexec offline check (a count; each refusal's error names the host)\n", n)
		if code == 0 {
			code = 1
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if hits == 0 {
		return code
	}
	names := make([]string, 0, len(tests))
	for n := range tests {
		names = append(names, n)
	}
	sort.Strings(names)
	fmt.Fprintf(os.Stderr, "testoffline: %d network lookups refused; tests running at the time: %s\n", hits, strings.Join(names, ", "))
	if code == 0 {
		code = 1
	}
	return code
}

func install() { net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: refuse} }

func refuse(context.Context, string, string) (net.Conn, error) {
	buf := make([]byte, 1<<20)
	dump := buf[:runtime.Stack(buf, true)]
	mu.Lock()
	hits++
	for _, m := range testFrame.FindAllSubmatch(dump, -1) {
		tests[string(m[1])] = true
	}
	mu.Unlock()
	return nil, errors.New("testoffline: tests may not reach the network")
}
