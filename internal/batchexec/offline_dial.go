package batchexec

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

// offlineHop refuses, under go test, a network hop that is not loopback unless
// a live opt-in is set. Every Google request, and every client built on the
// Chrome fingerprint dialers (ChromeHTTPClient), opens its connection through
// dialRawVia, which checks the direct target, the proxy, and the target a
// proxy would tunnel to; so these clients cannot reach Google from a test by
// accident, with or without a TestMain guard (MIK-11523: tests reached Google
// from a developer machine twice). Clients with their own transport are not
// covered here. A refusal is counted (netguard.NoteOfflineRefusal) so the test
// guard fails the run even when the test handled the error. Outside tests it
// allows everything.
func offlineHop(hop string) error {
	if !testing.Testing() || netguard.LiveTestsAllowed() || loopbackHop(hop) {
		return nil
	}
	netguard.NoteOfflineRefusal()
	return fmt.Errorf("batchexec: tests may not reach %s; set %s=1 (or %s=1) to run live tests", hop, netguard.LiveIntegrationEnv, netguard.LiveProbeEnv)
}

// loopbackHop reports whether hop (host or host:port) names this machine:
// localhost in any letter case, with or without a trailing dot, or a loopback
// IP address, bracketed or not.
func loopbackHop(hop string) bool {
	host, _, err := net.SplitHostPort(hop)
	if err != nil {
		host = strings.Trim(hop, "[]")
	}
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// fakeTunnelProxies holds the addresses of CONNECT proxies that tests start
// (registered from _test files only). Such a fake answers the tunnel itself and
// never forwards outside, so a test may tunnel any target name through it.
var fakeTunnelProxies sync.Map

// offlineTunnel checks the target a proxy at proxyAddr would tunnel to: a
// proxy a test did not start may forward anywhere.
func offlineTunnel(proxyAddr, target string) error {
	if _, fake := fakeTunnelProxies.Load(proxyAddr); fake {
		return nil
	}
	return offlineHop(target)
}
