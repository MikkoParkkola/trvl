package headless_test

import (
	"os"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/headless"
)

// The eight settings a packaged deployment sets one by one, and the value
// TRVL_HEADLESS stands in for each of them.
var eight = map[string]string{
	"TRVL_NO_TELEMETRY":            "1",
	"NO_TELEMETRY":                 "1",
	"DO_NOT_TRACK":                 "1",
	"TRVL_DISABLE_UPDATE_CHECK":    "1",
	"TRVL_NO_BROWSER_COOKIES":      "1",
	"TRVL_NO_TIER2_CDP":            "1",
	"TRVL_ALLOW_BROWSER_FALLBACKS": "false",
	"CI":                           "1",
}

// clearEnv unsets every name for the test, restoring the caller's values after.
func clearEnv(t *testing.T, names ...string) {
	t.Helper()
	for _, n := range names {
		t.Setenv(n, "")
		if err := os.Unsetenv(n); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTruthy(t *testing.T) {
	for in, want := range map[string]bool{
		"1": true, "true": true, "TRUE": true, " yes ": true, "on": true, "anything": true,
		"": false, " ": false, "0": false, "false": false, "False": false, "no": false, " NO ": false,
	} {
		if got := headless.Truthy(in); got != want {
			t.Errorf("Truthy(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestEnvImpliesAllEightWhenHeadless(t *testing.T) {
	clearEnv(t, "TRVL_HEADLESS")
	for name := range eight {
		clearEnv(t, name)
	}
	t.Setenv("TRVL_HEADLESS", "1")
	for name, want := range eight {
		if got := headless.Env(name); got != want {
			t.Errorf("Env(%s) = %q under TRVL_HEADLESS=1, want %q", name, got, want)
		}
	}
	if !headless.Enabled() {
		t.Error("Enabled() = false under TRVL_HEADLESS=1")
	}
}

func TestEnvIsPlainWhenNotHeadless(t *testing.T) {
	for name := range eight {
		clearEnv(t, name)
	}
	for _, off := range []string{"", "0", "false", "no"} {
		t.Setenv("TRVL_HEADLESS", off)
		for name := range eight {
			if got := headless.Env(name); got != "" {
				t.Errorf("TRVL_HEADLESS=%q: Env(%s) = %q, want empty", off, name, got)
			}
		}
		if headless.Enabled() {
			t.Errorf("Enabled() = true for TRVL_HEADLESS=%q", off)
		}
	}
}

func TestExplicitValueWinsOverHeadless(t *testing.T) {
	for name := range eight {
		clearEnv(t, name)
	}
	t.Setenv("TRVL_HEADLESS", "1")
	t.Setenv("TRVL_ALLOW_BROWSER_FALLBACKS", "true")
	t.Setenv("DO_NOT_TRACK", "0")
	if got := headless.Env("TRVL_ALLOW_BROWSER_FALLBACKS"); got != "true" {
		t.Errorf("explicit true was overridden: %q", got)
	}
	if got := headless.Env("DO_NOT_TRACK"); got != "0" {
		t.Errorf("explicit 0 was overridden: %q", got)
	}
}

// Headless never exports anything: child processes see the user's environment.
func TestHeadlessDoesNotTouchTheProcessEnvironment(t *testing.T) {
	for name := range eight {
		clearEnv(t, name)
	}
	t.Setenv("TRVL_HEADLESS", "1")
	for name := range eight {
		_ = headless.Env(name)
		if v, ok := os.LookupEnv(name); ok {
			t.Errorf("%s was set to %q in the process environment", name, v)
		}
	}
}

func TestOtherNamesAreNeverImplied(t *testing.T) {
	clearEnv(t, "SOME_OTHER_SETTING")
	t.Setenv("TRVL_HEADLESS", "1")
	if got := headless.Env("SOME_OTHER_SETTING"); got != "" {
		t.Errorf("Env of a name outside the eight = %q", got)
	}
}
