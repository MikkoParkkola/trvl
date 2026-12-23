package testutil

import (
	"os"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

const LiveIntegrationEnv = netguard.LiveIntegrationEnv

// RequireLiveIntegration keeps live-network integration tests out of the
// default suite while preserving an explicit opt-in for provider and MCP
// contract checks.
func RequireLiveIntegration(t *testing.T) {
	t.Helper()

	if testing.Short() {
		SkipWithReason(t, "skipping live integration test in short mode")
	}
	if strings.TrimSpace(os.Getenv(LiveIntegrationEnv)) == "" {
		SkipWithReason(t, "set TRVL_TEST_LIVE_INTEGRATIONS=1 to run live integration tests")
	}
}
