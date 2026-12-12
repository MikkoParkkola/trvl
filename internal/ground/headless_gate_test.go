package ground

import "testing"

// MIK-11198: TRVL_HEADLESS stands in for TRVL_ALLOW_BROWSER_FALLBACKS=false, and
// a value the user set (true) still wins over it.
func TestHeadlessKeepsBrowserFallbacksOffUnlessTheUserAsks(t *testing.T) {
	t.Setenv("TRVL_HEADLESS", "1")

	t.Setenv("TRVL_ALLOW_BROWSER_FALLBACKS", "")
	if browserFallbacksEnabled(SearchOptions{}) {
		t.Error("browser fallbacks are on under TRVL_HEADLESS=1 with nothing else set")
	}

	t.Setenv("TRVL_ALLOW_BROWSER_FALLBACKS", "true")
	if !browserFallbacksEnabled(SearchOptions{}) {
		t.Error("an explicit TRVL_ALLOW_BROWSER_FALLBACKS=true was overridden by TRVL_HEADLESS")
	}
}
