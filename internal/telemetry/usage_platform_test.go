package telemetry

import "testing"

// Round-3 item (8): usage is off on Windows, where privacy cannot be verified,
// and stays on for every other platform.
func TestUsagePlatformOKOnlyOffOnWindows(t *testing.T) {
	if usagePlatformOK("windows") {
		t.Fatal("usage must be off on Windows")
	}
	for _, goos := range []string{"linux", "darwin", "freebsd"} {
		if !usagePlatformOK(goos) {
			t.Fatalf("usage must be on for %s", goos)
		}
	}
}
