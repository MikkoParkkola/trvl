package cookies

import (
	"reflect"
	"runtime"
	"testing"
)

// MIK-11546: OpenBrowserForAuth hands the URL to the launcher as one argument,
// on the system the tests run on (the Windows CI job covers Windows).
func TestOpenBrowserForAuth_LaunchesOneArgumentCommand(t *testing.T) {
	const url = "https://open-argv.test/a?b=1&c=2|d=^e&f=%PATH%"
	origStart := browserAuthStart
	t.Cleanup(func() {
		browserAuthStart = origStart
		browserAuthOpened.mu.Lock()
		delete(browserAuthOpened.domains, "open-argv.test")
		browserAuthOpened.mu.Unlock()
	})
	var gotName string
	var gotArgs []string
	browserAuthStart = func(name string, args ...string) error {
		gotName, gotArgs = name, args
		return nil
	}

	if err := OpenBrowserForAuth(url); err != nil {
		t.Fatalf("OpenBrowserForAuth: %v", err)
	}

	want := map[string]struct {
		name string
		args []string
	}{
		"darwin":  {"open", []string{url}},
		"linux":   {"xdg-open", []string{url}},
		"windows": {"rundll32", []string{"url.dll,FileProtocolHandler", url}},
	}[runtime.GOOS]
	if want.name == "" {
		t.Skip("no browser launcher on " + runtime.GOOS)
	}
	if gotName != want.name || !reflect.DeepEqual(gotArgs, want.args) {
		t.Fatalf("launched %q %q, want %q %q", gotName, gotArgs, want.name, want.args)
	}
}
