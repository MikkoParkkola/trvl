package providers

import (
	"reflect"
	"strings"
	"testing"
)

// MIK-11546: the plain branches of defaultOpenURL hand the launcher exactly the
// command OpenURLArgv builds. The test sees it through the openURLStart seam, so
// every system is covered from any machine and no program starts.
func TestDefaultOpenURL_LaunchesTheBuiltCommand(t *testing.T) {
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
			orig := openURLStart
			t.Cleanup(func() { openURLStart = orig })
			var calls [][]string
			openURLStart = func(name string, args ...string) error {
				calls = append(calls, append([]string{name}, args...))
				return nil
			}
			if err := defaultOpenURL(c.goos, "", url); err != nil {
				t.Fatalf("defaultOpenURL: %v", err)
			}
			if want := [][]string{c.want}; !reflect.DeepEqual(calls, want) {
				t.Fatalf("launched %q, want %q", calls, want)
			}
		})
	}
}

// An error about a refused address repeats nothing of it: a challenge address can
// carry a token in its query.
func TestOpenURLInBrowser_ErrorsDoNotRepeatTheAddress(t *testing.T) {
	const marker = "SECRETMARKER4711"
	cases := []struct{ name, url string }{
		{"malformed escape", "https://example.com/%zz?token=" + marker},
		{"invalid control character", "https://example.com/?token=" + marker + "\x01"},
		{"not a web address", "file:///" + marker},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := 0
			withOpener(t, func(goos, pref, target string) error { calls++; return nil })
			err := openURLInBrowser(c.url, "")
			if err == nil {
				t.Fatal("want an error")
			}
			if strings.Contains(err.Error(), marker) {
				t.Fatalf("the error repeats part of the address: %v", err)
			}
			if calls != 0 {
				t.Fatalf("the opener was called %d times", calls)
			}
		})
	}
}

// A refused address or an unknown system is an error and starts nothing.
func TestDefaultOpenURL_ErrorsLaunchNothing(t *testing.T) {
	cases := []struct{ name, goos, url string }{
		{"file scheme", "linux", "file:///etc/passwd"},
		{"leading dash", "darwin", "-a Safari"},
		{"unknown system", "plan9", "https://open-argv.test/"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			orig := openURLStart
			t.Cleanup(func() { openURLStart = orig })
			calls := 0
			openURLStart = func(string, ...string) error { calls++; return nil }
			if err := defaultOpenURL(c.goos, "", c.url); err == nil {
				t.Fatal("want an error")
			}
			if calls != 0 {
				t.Fatalf("the launcher was started %d times", calls)
			}
		})
	}
}
