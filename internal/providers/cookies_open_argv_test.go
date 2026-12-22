package providers

import (
	"reflect"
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
