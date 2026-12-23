package batchexec

import (
	"net"
	neturl "net/url"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

// registerFakeTunnelProxy marks a CONNECT proxy this test started, which never
// forwards outside, as one the offline check lets tunnel. Call it after the
// cleanup that closes the proxy's listener: cleanups run last-first, so the
// proxy is unregistered before its port is released.
func registerFakeTunnelProxy(t *testing.T, addr string) {
	t.Helper()
	fakeTunnelProxies.Store(addr, true)
	t.Cleanup(func() { fakeTunnelProxies.Delete(addr) })
}

// takeRefusals drains the refusal count and checks it is exactly want, so an
// unexpected refusal elsewhere is never drained silently.
func takeRefusals(t *testing.T, want int64) {
	t.Helper()
	if n := netguard.TakeOfflineRefusals(); n != want {
		t.Errorf("offline refusals counted = %d, want %d", n, want)
	}
}

func offlineTest(t *testing.T) {
	t.Helper()
	t.Setenv(netguard.LiveIntegrationEnv, "")
	t.Setenv(netguard.LiveProbeEnv, "")
	takeRefusals(t, 0)
}

// Under test, the dial every Google request (and every Chrome-fingerprint
// client) goes through refuses a hop that is not loopback unless a live opt-in
// is set, and names the variable, so no package can reach Google by accident,
// with or without a TestMain guard (MIK-11523).
func TestOfflineHopRefusesOutsideHostsUnderTest(t *testing.T) {
	offlineTest(t)
	for hop, refused := range map[string]bool{
		"www.google.com:443": true,
		"203.0.113.7:443":    true,
		"127.0.0.1:8443":     false,
		"[::1]:8443":         false,
		"[::1]":              false,
		"localhost:8443":     false,
		"LOCALHOST:8443":     false,
		"localhost.:8443":    false,
	} {
		err := offlineHop(hop)
		if refused != (err != nil) {
			t.Errorf("offlineHop(%q) = %v, want refused=%v", hop, err, refused)
		}
		if err != nil && !strings.Contains(err.Error(), netguard.LiveIntegrationEnv) {
			t.Errorf("offlineHop(%q) error %q does not name %s", hop, err, netguard.LiveIntegrationEnv)
		}
	}
	takeRefusals(t, 2)
	t.Setenv(netguard.LiveProbeEnv, "1")
	if err := offlineHop("www.google.com:443"); err != nil {
		t.Errorf("with a live opt-in set, offlineHop refused: %v", err)
	}
	takeRefusals(t, 0)
}

// The socket's resolved peer must be loopback too: a name taken as loopback
// that resolves elsewhere is refused at connect time.
func TestOfflineDialControlRefusesAnOutsidePeer(t *testing.T) {
	offlineTest(t)
	if err := offlineDialControl("tcp", "203.0.113.7:443", nil); err == nil {
		t.Error("connect to an outside peer allowed under test")
	}
	if err := offlineDialControl("tcp", "127.0.0.1:443", nil); err != nil {
		t.Errorf("connect to a loopback peer refused: %v", err)
	}
	takeRefusals(t, 1)
}

// The refusal comes before any lookup or socket: an outside name is refused by
// dialRawVia itself, so the package's resolver guard records no hit.
func TestDialRawViaRefusesAnOutsideHostBeforeDialing(t *testing.T) {
	offlineTest(t)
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
	takeRefusals(t, 1)
}

// A local proxy a test did not start may forward anywhere, so under test it is
// never asked for a tunnel, whatever the target: the dial is refused before any
// CONNECT is sent, and counted.
func TestDialRawViaSendsNoConnectToAnUnregisteredProxy(t *testing.T) {
	offlineTest(t)
	t.Setenv(netguard.AllowPrivateProxyEnv, "1") // a developer's local proxy, allowed
	for _, target := range []string{"www.google.com:443", "127.0.0.1:9"} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		got := make(chan string, 1)
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				got <- ""
				return
			}
			defer func() { _ = conn.Close() }()
			_ = conn.SetReadDeadline(time.Now().Add(time.Second))
			buf := make([]byte, 64)
			n, _ := conn.Read(buf)
			got <- string(buf[:n])
		}()
		proxy := &neturl.URL{Scheme: "http", Host: ln.Addr().String()}
		conn, err := dialRawVia(testContext(t), "tcp", target, proxy)
		if err == nil {
			_ = conn.Close()
			t.Errorf("tunnel to %s through an unregistered local proxy succeeded under test", target)
		} else if !strings.Contains(err.Error(), netguard.LiveIntegrationEnv) {
			t.Errorf("target %s: err = %v, want the offline refusal naming %s", target, err, netguard.LiveIntegrationEnv)
		}
		select {
		case req := <-got:
			if req != "" {
				t.Errorf("target %s: the proxy was sent %q, want nothing", target, req)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("target %s: the proxy's read did not finish", target)
		}
		_ = ln.Close()
	}
	takeRefusals(t, 2)
}
