package testutil

import (
	"os"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

const LiveProbeEnv = netguard.LiveProbeEnv

// RequireLiveProbe keeps live-network probe tests out of the default unit path
// while preserving an explicit opt-in for wire-format verification work.
func RequireLiveProbe(t *testing.T) {
	t.Helper()

	if testing.Short() {
		SkipWithReason(t, "skipping live probe in short mode")
	}
	if strings.TrimSpace(os.Getenv(LiveProbeEnv)) == "" {
		SkipWithReason(t, "set TRVL_TEST_LIVE_PROBES=1 to run live probe tests")
	}
}
