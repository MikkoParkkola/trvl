package cookies

import (
	"reflect"
	"strings"
	"testing"
)

// MIK-11546: a URL reaches the browser launcher as one argument. These tests
// pin the exact command for each system with literal expected values.

// urlsWithSyntax holds characters that mean something to a command shell. want
// is the serialised address the launcher receives: parsed and written out
// again, with a space written %20 and a double quote %22 wherever they sit
// (the query included), so the argument holds neither.
var urlsWithSyntax = []struct{ name, url, want string }{
	{"plain", "https://example.com/path?q=1", "https://example.com/path?q=1"},
	{"ampersand and pipe", "https://example.com/?a=1&b=2|c", "https://example.com/?a=1&b=2|c"},
	{"caret and percent variable", "https://example.com/?x=^y&z=%PATH%", "https://example.com/?x=^y&z=%PATH%"},
	{"double and single quotes", `https://example.com/?q="a"&r='b'`, "https://example.com/?q=%22a%22&r='b'"},
	{"semicolon and backtick", "https://example.com/?a=1;b=`c`", "https://example.com/?a=1;b=`c`"},
	{"command substitution", "https://example.com/$(calc)", "https://example.com/$(calc)"},
	{"spaces and parentheses", "https://example.com/a b (c)", "https://example.com/a%20b%20%28c%29"},
	{"space in the query", "https://example.com/?a b", "https://example.com/?a%20b"},
	{"quote in the path", `https://example.com/"q"`, "https://example.com/%22q%22"},
	{"space and quote in the fragment", `https://example.com/#a b"c`, "https://example.com/#a%20b%22c"},
	{"redirection", "https://example.com/?a=1>out<in", "https://example.com/?a=1>out<in"},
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
				want := append(append([]string{}, c.prefix...), u.want)
				if !reflect.DeepEqual(args, want) {
					t.Fatalf("args = %q, want %q", args, want)
				}
			})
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
		{"single dash", "-x", ""},
		{"long option", "--help", "help"},
		{"bare host", "example.com", "example.com"},
		{"leading space", " https://example.com", ""},
		{"tab inside the scheme", "java\tscript:x", ""},
		{"newline after the scheme", "https://example.com/\nx", ""},
		{"invalid escape in the path", "https://example.com/%PATH%", "PATH"},
		{"quote in the host", `https://exa"mple.com/`, "mple"},
		{"port without a host", "https://:443/path", "443"},
		{"port only, no path", "https://:80", ""},
	}
	for _, goos := range []string{"darwin", "linux", "windows"} {
		for _, c := range cases {
			t.Run(goos+"/"+c.name, func(t *testing.T) {
				name, args, err := OpenURLArgv(goos, c.url)
				if err == nil || name != "" || len(args) != 0 {
					t.Fatalf("got %q %q %v, want an error and nothing built", name, args, err)
				}
				if c.mustNotAppear != "" && strings.Contains(err.Error(), c.mustNotAppear) {
					t.Fatalf("the error repeats part of the address: %v", err)
				}
			})
		}
	}
}

// The scheme is accepted in any case and the address is passed on in its
// serialised form, which writes the scheme in lower case.
func TestOpenURLArgv_AcceptsHTTPAndHTTPSInAnyCase(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"https://example.com", "https://example.com"},
		{"HTTP://example.com", "http://example.com"},
		{"HtTpS://example.com/a?b=c", "https://example.com/a?b=c"},
	} {
		_, args, err := OpenURLArgv("linux", c.in)
		if err != nil {
			t.Fatalf("%q: %v", c.in, err)
		}
		if !reflect.DeepEqual(args, []string{c.want}) {
			t.Fatalf("%q: args = %q, want %q", c.in, args, []string{c.want})
		}
	}
}

// OpenURLTarget is the cleaned address OpenURLArgv passes on; a caller that
// needs the address by itself (the macOS preference attempt) gets the same one.
func TestOpenURLTarget_IsTheSerialisedAddress(t *testing.T) {
	for _, u := range urlsWithSyntax {
		got, err := OpenURLTarget(u.url)
		if err != nil {
			t.Fatalf("%s: %v", u.name, err)
		}
		if got != u.want {
			t.Errorf("%s: target = %q, want %q", u.name, got, u.want)
		}
	}
	if got, err := OpenURLTarget("file:///etc/passwd"); err == nil || got != "" {
		t.Errorf("a file address gave %q, %v; want an error and nothing", got, err)
	}
}

// Unicode spaces and separators never reach a launcher raw: net/url writes them
// percent-encoded in the host, path and fragment (so the literal below is what
// is passed on), and the closing check refuses one it leaves raw, in the query.
func TestOpenURLTarget_UnicodeSpaces(t *testing.T) {
	for _, c := range []struct {
		name string
		r    rune
		pct  string
	}{
		{"no-break space", 0xa0, "%C2%A0"},
		{"line separator", 0x2028, "%E2%80%A8"},
		{"paragraph separator", 0x2029, "%E2%80%A9"},
	} {
		ch := string(c.r)
		for _, row := range []struct{ where, in, want string }{
			{"host", "https://exa" + ch + "mple.com/", "https://exa" + c.pct + "mple.com/"},
			{"path", "https://example.com/a" + ch + "b", "https://example.com/a" + c.pct + "b"},
			{"fragment", "https://example.com/#a" + ch + "b", "https://example.com/#a" + c.pct + "b"},
		} {
			got, err := OpenURLTarget(row.in)
			if err != nil || got != row.want {
				t.Errorf("%s in the %s: got %q, %v; want %q", c.name, row.where, got, err, row.want)
			}
		}
		if got, err := OpenURLTarget("https://example.com/?q=a" + ch + "b"); err == nil || got != "" {
			t.Errorf("%s in the query: got %q, %v; want an error and nothing", c.name, got, err)
		}
	}
}

// StartLauncher starts a program without waiting for it. A program that does not
// exist is an error.
func TestStartLauncher_ReportsAMissingProgram(t *testing.T) {
	if err := StartLauncher("trvl-no-such-launcher-for-this-test"); err == nil {
		t.Fatal("want an error")
	}
}

func TestOpenURLArgv_UnknownSystemIsAnError(t *testing.T) {
	for _, goos := range []string{"plan9", "freebsd", ""} {
		if name, args, err := OpenURLArgv(goos, "https://example.com"); err == nil || name != "" || len(args) != 0 {
			t.Errorf("%q: got %q %q %v, want an error and nothing built", goos, name, args, err)
		}
	}
}
