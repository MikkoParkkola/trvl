package travelctx

import "testing"

// MIK-11198: TRVL_HEADLESS stands in for CI=1, which is one of the settings that
// forbids the network geo lookup. Every other way to forbid it is explicitly off,
// so only the implied CI can be what does it.
func TestHeadlessImpliesCIForTheGeoKillSwitch(t *testing.T) {
	t.Setenv("TRVL_NO_GEO", "0")
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("GITLAB_CI", "")
	t.Setenv("TRVL_HEADLESS", "1")

	t.Setenv("CI", "0")
	if geoDisabledByEnv() {
		t.Fatal("with CI explicitly off, the geo lookup must stay allowed")
	}
	t.Setenv("CI", "")
	if !geoDisabledByEnv() {
		t.Error("TRVL_HEADLESS=1 does not imply CI: the geo lookup would still run")
	}
}
