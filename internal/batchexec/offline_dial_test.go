package batchexec

import (
	"net"
	neturl "net/url"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

// registerFakeTunnelProxy marks a CONNECT proxy this test started, which never
// forwards outside, as one the offline check lets tunnel any target name.
func registerFakeTunnelProxy(t *testing.T, addr string) {
	t.Helper()
	fakeTunnelProxies.Store(addr, true)
	t.Cleanup(func() { fakeTunnelProxies.Delete(addr) })
}

// Under test, the dial every Google request (and every Chrome-fingerprint
// client) goes through refuses a hop that is not loopback unless a live opt-in
// is set, and names the variable, so no package can reach Google by accident,
// with or without a TestMain guard (MIK-11523).
func TestOfflineHopRefusesOutsideHostsUnderTest(t *testing.T) {
	t.Setenv(netguard.LiveIntegrationEnv, "")
	t.Setenv(netguard.LiveProbeEnv, "")
	for hop, refused := range map[string]bool{
		"www.google.com:443": true,
		"203.0.113.7:443":    true,
		"127.0.0.1:8443":     false,
		"[::1]:8443":         false,
		"localhost:8443":     false,
		"LOCALHOST:8443":     false,
		"localhost.:8443":    false,
		"[::1]":              false,
	} {
		err := offlineHop(hop)
		if refused != (err != nil) {
			t.Errorf("offlineHop(%q) = %v, want refused=%v", hop, err, refused)
		}
		if err != nil && !strings.Contains(err.Error(), netguard.LiveIntegrationEnv) {
			t.Errorf("offlineHop(%q) error %q does not name %s", hop, err, netguard.LiveIntegrationEnv)
		}
	}
	t.Setenv(netguard.LiveProbeEnv, "1")
	if err := offlineHop("www.google.com:443"); err != nil {
		t.Errorf("with a live opt-in set, offlineHop refused: %v", err)
	}
	netguard.TakeOfflineRefusals() // the refusals above were the point
}

// The refusal comes before any lookup or socket: an outside name is refused by
// dialRawVia itself, so the package's resolver guard records no hit.
func TestDialRawViaRefusesAnOutsideHostBeforeDialing(t *testing.T) {
	t.Setenv(netguard.LiveIntegrationEnv, "")
	t.Setenv(netguard.LiveProbeEnv, "")
	conn, err := dialRawVia(testContext(t), "tcp", "offline-dial-check.example:443", nil)
	if err == nil {
		_ = conn.Close()
		t.Fatal("dial to an outside host succeeded under test")
	}
	if !strings.Contains(err.Error(), netguard.LiveIntegrationEnv) {
		t.Errorf("dial error = %v, want the offline refusal naming %s", err, netguard.LiveIntegrationEnv)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	conn, err = dialRawVia(testContext(t), "tcp", ln.Addr().String(), nil)
	if err != nil {
		t.Fatalf("loopback dial refused: %v", err)
	}
	_ = conn.Close()
	netguard.TakeOfflineRefusals() // the refusals above were the point
}

// A loopback proxy that a test did not start may forward anywhere, so the
// target it would tunnel to is checked as well: an outside target is refused
// before any CONNECT is sent, and the refusal is counted for GuardMain.
func TestDialRawViaRefusesAnOutsideTargetThroughALocalProxy(t *testing.T) {
	t.Setenv(netguard.LiveIntegrationEnv, "")
	t.Setenv(netguard.LiveProbeEnv, "")
	t.Setenv(netguard.AllowPrivateProxyEnv, "1") // a developer's local proxy, allowed
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	got := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		buf := make([]byte, 64)
		n, _ := conn.Read(buf)
		got <- string(buf[:n])
	}()
	netguard.TakeOfflineRefusals()
	proxy := &neturl.URL{Scheme: "http", Host: ln.Addr().String()}
	conn, err := dialRawVia(testContext(t), "tcp", "www.google.com:443", proxy)
	if err == nil {
		_ = conn.Close()
		t.Fatal("tunnel to an outside target through a local proxy succeeded under test")
	}
	if !strings.Contains(err.Error(), netguard.LiveIntegrationEnv) {
		t.Errorf("err = %v, want the offline refusal naming %s", err, netguard.LiveIntegrationEnv)
	}
	select {
	case req := <-got:
		if strings.Contains(req, "CONNECT") {
			t.Errorf("the proxy was asked %q", req)
		}
	default:
	}
	if n := netguard.TakeOfflineRefusals(); n != 1 {
		t.Errorf("refusals counted = %d, want 1", n)
	}
}
