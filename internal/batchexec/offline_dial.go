package batchexec

import (
	"fmt"
	"net"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

// offlineHop refuses, under go test, a network hop that is not loopback unless
// a live opt-in is set. Every Google request, and every client built on the
// Chrome fingerprint dialers, opens its connection through dialRawVia, so this
// one check keeps every package's tests off Google, with or without a TestMain
// guard (MIK-11523: tests reached Google from a developer machine twice). A
// proxy hop is judged by the proxy's address, since that is where the socket
// goes. Outside tests it allows everything.
func offlineHop(hop string) error {
	if !testing.Testing() || netguard.LiveTestsAllowed() {
		return nil
	}
	host, _, err := net.SplitHostPort(hop)
	if err != nil {
		host = hop
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("batchexec: tests may not reach %s; set %s=1 (or %s=1) to run live tests", hop, netguard.LiveIntegrationEnv, netguard.LiveProbeEnv)
}
