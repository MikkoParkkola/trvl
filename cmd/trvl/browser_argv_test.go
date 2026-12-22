package main

import (
	"reflect"
	"testing"
)

// MIK-11546: openBrowserOn hands the launcher exactly the command OpenURLArgv
// builds. The test sees it through the browserLaunch seam, so every system is
// covered from any machine and no program starts.
func TestOpenBrowserOn_LaunchesTheBuiltCommand(t *testing.T) {
	const url = "https://open-argv.test/a?b=1&c=2|d=^e&f=%PATH%"
	cases := []struct {
		goos string
		want []string
	}{
		{"darwin", []string{"open", url}},
		{"linux", []string{"xdg-open", url}},
		{"windows", []string{"rundll32", "url.dll,FileProtocolHandler", url}},
	}
	for _, c := range cases {
		t.Run(c.goos, func(t *testing.T) {
			orig := browserLaunch
			t.Cleanup(func() { browserLaunch = orig })
			var calls [][]string
			browserLaunch = func(name string, args ...string) error {
				calls = append(calls, append([]string{name}, args...))
				return nil
			}
			if err := openBrowserOn(c.goos, url); err != nil {
				t.Fatalf("openBrowserOn: %v", err)
			}
			if want := [][]string{c.want}; !reflect.DeepEqual(calls, want) {
				t.Fatalf("launched %q, want %q", calls, want)
			}
		})
	}
}

// A refused address or an unknown system is an error and starts nothing.
func TestOpenBrowserOn_ErrorsLaunchNothing(t *testing.T) {
	cases := []struct{ name, goos, url string }{
		{"file scheme", "linux", "file:///etc/passwd"},
		{"leading dash", "darwin", "-a Safari"},
		{"empty address", "windows", ""},
		{"unknown system", "plan9", "https://open-argv.test/"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			orig := browserLaunch
			t.Cleanup(func() { browserLaunch = orig })
			calls := 0
			browserLaunch = func(string, ...string) error { calls++; return nil }
			if err := openBrowserOn(c.goos, c.url); err == nil {
				t.Fatal("want an error")
			}
			if calls != 0 {
				t.Fatalf("the launcher was started %d times", calls)
			}
		})
	}
}

// openBrowser itself still refuses an empty address.
func TestOpenBrowser_EmptyAddressIsAnError(t *testing.T) {
	if err := openBrowser(""); err == nil {
		t.Fatal("want an error")
	}
}
