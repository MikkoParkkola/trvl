package telemetry

import "testing"

// MIK-11198: TRVL_HEADLESS stands in for each telemetry opt-out and for CI. Each
// gate is proven alone: every other setting is explicitly off, so only the one
// left unset can be what suppresses the heartbeat.
func TestHeadlessImpliesEachHeartbeatOptOut(t *testing.T) {
	eight := []string{
		"TRVL_NO_TELEMETRY", "NO_TELEMETRY", "DO_NOT_TRACK", "TRVL_DISABLE_UPDATE_CHECK",
		"TRVL_NO_BROWSER_COOKIES", "TRVL_NO_TIER2_CDP", "TRVL_ALLOW_BROWSER_FALLBACKS", "CI",
	}
	// Other CI providers' variables would make the heartbeat quiet on their own.
	for _, name := range []string{
		"CONTINUOUS_INTEGRATION", "GITHUB_ACTIONS", "GITLAB_CI", "CIRCLECI", "TRAVIS", "BUILDKITE",
		"DRONE", "JENKINS_URL", "TEAMCITY_VERSION", "BITBUCKET_BUILD_NUMBER", "APPVEYOR", "CODEBUILD_BUILD_ID",
	} {
		t.Setenv(name, "")
	}
	t.Setenv("TRVL_HEADLESS", "1")

	allOffExcept := func(except string) {
		for _, name := range eight {
			if name == except {
				t.Setenv(name, "")
				continue
			}
			t.Setenv(name, "0")
		}
	}

	allOffExcept("")
	if suppressedExceptTest("1.2.3") {
		t.Fatal("with every setting explicitly off, the heartbeat must not be suppressed")
	}

	for _, gate := range []string{"TRVL_NO_TELEMETRY", "NO_TELEMETRY", "DO_NOT_TRACK", "CI"} {
		allOffExcept(gate)
		if !suppressedExceptTest("1.2.3") {
			t.Errorf("TRVL_HEADLESS=1 does not imply %s: the heartbeat still fires", gate)
		}
	}
}
