package cookies

import (
	"reflect"
	"testing"
)

// MIK-11546: OpenBrowserForAuth hands the launcher exactly the command
// OpenURLArgv builds, for every system, from any machine.

func withAuthSeam(t *testing.T, goos string) (calls *[][]string) {
	t.Helper()
	origStart, origGOOS := browserAuthStart, browserAuthGOOS
	var recorded [][]string
	browserAuthStart = func(name string, args ...string) error {
		recorded = append(recorded, append([]string{name}, args...))
		return nil
	}
	browserAuthGOOS = goos
	t.Cleanup(func() {
		browserAuthStart, browserAuthGOOS = origStart, origGOOS
		browserAuthOpened.mu.Lock()
		delete(browserAuthOpened.domains, "open-argv.test")
		browserAuthOpened.mu.Unlock()
	})
	return &recorded
}

func TestOpenBrowserForAuth_LaunchesTheBuiltCommand(t *testing.T) {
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
			calls := withAuthSeam(t, c.goos)
			if err := OpenBrowserForAuth(url); err != nil {
				t.Fatalf("OpenBrowserForAuth: %v", err)
			}
			if want := [][]string{c.want}; !reflect.DeepEqual(*calls, want) {
				t.Fatalf("launched %q, want %q", *calls, want)
			}
		})
	}
}

// A refused address or an unknown system is an error: nothing is launched and
// the domain is not recorded as opened, so a later valid call still works.
func TestOpenBrowserForAuth_ErrorsLaunchNothing(t *testing.T) {
	cases := []struct{ name, goos, url string }{
		{"file scheme", "linux", "file:///etc/passwd"},
		{"leading dash", "darwin", "-a Safari"},
		{"empty address", "windows", ""},
		{"unknown system", "plan9", "https://open-argv.test/"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := withAuthSeam(t, c.goos)
			browserAuthOpened.mu.Lock()
			before := len(browserAuthOpened.domains)
			browserAuthOpened.mu.Unlock()

			if err := OpenBrowserForAuth(c.url); err == nil {
				t.Fatal("want an error")
			}
			if len(*calls) != 0 {
				t.Fatalf("the launcher was started: %q", *calls)
			}
			browserAuthOpened.mu.Lock()
			after := len(browserAuthOpened.domains)
			browserAuthOpened.mu.Unlock()
			if after != before {
				t.Fatalf("a refused call recorded a domain (%d -> %d)", before, after)
			}
		})
	}
}
