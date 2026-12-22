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

// Only an http or https address with a host is opened. The error names the
// scheme problem and nothing else from the address.
func TestOpenURLArgv_RefusesOtherAddresses(t *testing.T) {
	cases := []struct{ name, url, mustNotAppear string }{
		{"leading dash", "-a Safari https://example.com", "Safari"},
		{"file scheme", "file:///etc/passwd", "passwd"},
		{"script scheme", "javascript:alert(1)", "alert"},
		{"empty", "", ""},
		{"no scheme", "//example.com", "example.com"},
		{"no host", "https://", ""},
		{"other scheme", "ftp://example.com/secret", "secret"},
	}
	for _, goos := range []string{"darwin", "linux", "windows"} {
		for _, c := range cases {
			t.Run(goos+"/"+c.name, func(t *testing.T) {
				name, args, err := OpenURLArgv(goos, c.url)
				if err == nil || name != "" || args != nil {
					t.Fatalf("got %q %q %v, want an error and nothing built", name, args, err)
				}
				if c.mustNotAppear != "" && strings.Contains(err.Error(), c.mustNotAppear) {
					t.Fatalf("the error repeats part of the address: %v", err)
				}
			})
		}
	}
}

func TestOpenURLArgv_AcceptsHTTPAndHTTPSInAnyCase(t *testing.T) {
	for _, u := range []string{"https://example.com", "HTTP://example.com", "Https://example.com/a?b=c"} {
		_, args, err := OpenURLArgv("linux", u)
		if err != nil {
			t.Fatalf("%q: %v", u, err)
		}
		if len(args) != 1 || args[0] != u {
			t.Fatalf("%q: args = %q, want the address unchanged", u, args)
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
