package selfupdate

import "testing"

// MIK-11198: TRVL_HEADLESS stands in for the update-check kill switch and for
// CI. Each gate is proven alone with every other setting explicitly off.
func TestHeadlessImpliesTheUpdateCheckOptOuts(t *testing.T) {
	eight := []string{
		"TRVL_NO_TELEMETRY", "NO_TELEMETRY", "DO_NOT_TRACK", "TRVL_DISABLE_UPDATE_CHECK",
		"TRVL_NO_BROWSER_COOKIES", "TRVL_NO_TIER2_CDP", "TRVL_ALLOW_BROWSER_FALLBACKS", "CI",
	}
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
	if IsCIEnv() {
		t.Fatal("with every setting explicitly off, IsCIEnv must be false")
	}
	for _, gate := range []string{"TRVL_DISABLE_UPDATE_CHECK", "CI"} {
		allOffExcept(gate)
		if !IsCIEnv() {
			t.Errorf("TRVL_HEADLESS=1 does not imply %s: update notices would still run", gate)
		}
	}
}
