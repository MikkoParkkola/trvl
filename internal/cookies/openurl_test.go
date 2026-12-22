package cookies

import (
	"reflect"
	"strings"
	"testing"
)

// MIK-11546: a URL reaches the browser launcher as one argument. These tests
// pin the exact command for each system with literal expected values.

// urlsWithSyntax holds characters that mean something to a command shell.
var urlsWithSyntax = []struct{ name, url string }{
	{"plain", "https://example.com/path?q=1"},
	{"ampersand and pipe", "https://example.com/?a=1&b=2|c"},
	{"caret and percent variable", "https://example.com/?x=^y&z=%PATH%"},
	{"double and single quotes", `https://example.com/?q="a"&r='b'`},
	{"semicolon and backtick", "https://example.com/?a=1;b=`c`"},
	{"command substitution", "https://example.com/$(calc)"},
	{"spaces and parentheses", "https://example.com/a b (c)"},
	{"redirection", "https://example.com/?a=1>out<in"},
}

func TestOpenURLArgv_OneArgumentPerSystem(t *testing.T) {
	cases := []struct {
		goos, name string
		prefix     []string
	}{
		{"darwin", "open", nil},
		{"linux", "xdg-open", nil},
		{"windows", "rundll32", []string{"url.dll,FileProtocolHandler"}},
	}
	for _, c := range cases {
		for _, u := range urlsWithSyntax {
			t.Run(c.goos+"/"+u.name, func(t *testing.T) {
				name, args, err := OpenURLArgv(c.goos, u.url)
				if err != nil {
					t.Fatalf("error: %v", err)
				}
				if name != c.name {
					t.Fatalf("name = %q, want %q", name, c.name)
				}
				want := append(append([]string{}, c.prefix...), u.url)
				if !reflect.DeepEqual(args, want) {
					t.Fatalf("args = %q, want %q", args, want)
				}
			})
		}
	}
}

// No system goes through a shell or a command interpreter.
func TestOpenURLArgv_NeverUsesAShell(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		name, args, err := OpenURLArgv(goos, "https://example.com/?a=1&b=2")
		if err != nil {
			t.Fatalf("%s: %v", goos, err)
		}
		for _, banned := range []string{"cmd", "cmd.exe", "sh", "bash", "powershell", "start", "/c", "-c"} {
			if strings.EqualFold(name, banned) {
				t.Errorf("%s: the executable is %q", goos, name)
			}
			for _, a := range args {
				if strings.EqualFold(a, banned) {
					t.Errorf("%s: an argument is %q", goos, a)
				}
			}
		}
	}
}

func TestOpenURLArgv_UnknownSystemIsAnError(t *testing.T) {
	for _, goos := range []string{"plan9", "freebsd", ""} {
		if name, args, err := OpenURLArgv(goos, "https://example.com"); err == nil || name != "" || args != nil {
			t.Errorf("%q: got %q %q %v, want an error and nothing built", goos, name, args, err)
		}
	}
}
