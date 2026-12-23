package batchexec

import (
	"net"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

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
}
