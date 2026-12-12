// Package headless is the one switch for packaged deployments (containers,
// services): TRVL_HEADLESS stands in for eight settings that otherwise have to
// be set one by one (MIK-11198).
//
// It never writes to the process environment, so a child process sees only what
// the user set. A reader that used to call os.Getenv(name) for one of the eight
// calls Env(name) instead and parses the answer exactly as before; a value the
// user set always wins.
package headless

import (
	"os"
	"strings"
)

// Switch is the environment variable that turns headless mode on.
const Switch = "TRVL_HEADLESS"

// implied is what TRVL_HEADLESS stands in for, name by value.
var implied = map[string]string{
	"TRVL_NO_TELEMETRY":            "1",
	"NO_TELEMETRY":                 "1",
	"DO_NOT_TRACK":                 "1",
	"TRVL_DISABLE_UPDATE_CHECK":    "1",
	"TRVL_NO_BROWSER_COOKIES":      "1",
	"TRVL_NO_TIER2_CDP":            "1",
	"TRVL_ALLOW_BROWSER_FALLBACKS": "false",
	"CI":                           "1",
}

// Truthy reports whether a switch value means on: after trimming and
// lower-casing, empty, "0", "false" and "no" are off and anything else is on.
func Truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "0", "false", "no":
		return false
	}
	return true
}

// Enabled reports whether TRVL_HEADLESS is on.
func Enabled() bool { return Truthy(os.Getenv(Switch)) }

// Env is os.Getenv for one of the eight settings, plus what TRVL_HEADLESS
// stands in for. A non-empty value the user set is returned as it is; when it
// is unset or empty and headless mode is on, the implied value is returned.
// Any other name, or headless mode off, behaves as os.Getenv.
func Env(name string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	if d, ok := implied[name]; ok && Enabled() {
		return d
	}
	return ""
}
