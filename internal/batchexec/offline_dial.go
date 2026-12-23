package batchexec

import (
	"fmt"
	"net"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

// Under go test, with no live opt-in, the Chrome-fingerprint dial (dialRawVia,
// behind every Google request and every ChromeHTTPClient) reaches this machine
// only (MIK-11523: tests reached Google from a developer machine twice). It
// checks the name before any lookup (offlineHop), the resolved peer at connect
// time (offlineDialControl), and sends a CONNECT only to a fake proxy a test
// registered (offlineTunnel). Each refusal is counted
// (netguard.NoteOfflineRefusal) so the test guard fails the run even when the
// test handled the error. Clients with their own transport are not covered
// here. Outside tests, and with an opt-in, everything is allowed.

// offline reports whether the offline rules apply.
func offline() bool { return testing.Testing() && !netguard.LiveTestsAllowed() }

// offlineRefusal counts a refusal and names the opt-in.
func offlineRefusal(what string) error {
	netguard.NoteOfflineRefusal()
	return fmt.Errorf("batchexec: tests may not reach %s; set %s=1 (or %s=1) to run live tests", what, netguard.LiveIntegrationEnv, netguard.LiveProbeEnv)
}

// offlineHop refuses a hop (host or host:port) that does not name this machine.
func offlineHop(hop string) error {
	if !offline() || loopbackHop(hop) {
		return nil
	}
	return offlineRefusal(hop)
}

// offlineDialControl refuses a socket whose resolved peer is not loopback, so a
// name taken as local cannot resolve its way out.
func offlineDialControl(_, address string, _ syscall.RawConn) error {
	if !offline() {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return offlineRefusal(address)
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
// never forwards outside.
var fakeTunnelProxies sync.Map

// offlineTunnel lets a CONNECT go only to a registered fake proxy: any other
// proxy may forward anywhere, whatever the target looks like.
func offlineTunnel(proxyAddr, target string) error {
	if !offline() {
		return nil
	}
	if _, fake := fakeTunnelProxies.Load(proxyAddr); fake {
		return nil
	}
	return offlineRefusal(target + " through the proxy at " + proxyAddr)
}
