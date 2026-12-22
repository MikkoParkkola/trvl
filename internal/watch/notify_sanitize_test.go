package watch

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// MIK-11546: the notification text sanitiser and the piece clip. Every
// expectation here is a literal written in this file; none is computed by the
// code under test.

func TestSanitizeNotifyText_Literal(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"plain", "plain text", "plain text"},
		{"empty", "", ""},
		{"nul", "a\x00b", "a b"},
		{"tab", "a\tb", "a b"},
		{"lf", "a\nb", "a b"},
		{"crlf is two spaces", "a\r\nb", "a  b"},
		{"first C0", "a\u0001b", "a b"},
		{"last C0", "a\u001fb", "a b"},
		{"space stays", "a b", "a b"},
		{"tilde stays", "a~b", "a~b"},
		{"DEL", "a\u007fb", "a b"},
		{"first C1", "a\u0080b", "a b"},
		{"NEL (C1)", "a\u0085b", "a b"},
		{"last C1", "a\u009fb", "a b"},
		{"no-break space stays", "a b", "a b"},
		{"first after C1 stays", "a¡b", "a¡b"},
		{"bidi 202A", "a‪b", "a b"},
		{"bidi 202B", "a‫b", "a b"},
		{"bidi 202C", "a‬b", "a b"},
		{"bidi 202D", "a‭b", "a b"},
		{"bidi 202E", "a‮b", "a b"},
		{"bidi 2066", "a⁦b", "a b"},
		{"bidi 2067", "a⁧b", "a b"},
		{"bidi 2068", "a⁨b", "a b"},
		{"bidi 2069", "a⁩b", "a b"},
		{"accents and CJK stay", "café über 中文", "café über 中文"},
		{"invalid UTF-8 becomes the replacement character", "a\xffb", "a\xef\xbf\xbdb"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := sanitizeNotifyText(c.in); got != c.want {
				t.Errorf("sanitizeNotifyText(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestSanitizeNotifyText_CapIs255Runes(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"255 stays", strings.Repeat("a", 255), strings.Repeat("a", 255)},
		{"256 is cut to 255", strings.Repeat("a", 256), strings.Repeat("a", 255)},
		{"300 is cut to 255", strings.Repeat("a", 300), strings.Repeat("a", 255)},
		{"three-byte runes are counted as runes", strings.Repeat("中", 300), strings.Repeat("中", 255)},
		{"controls become spaces before the cut", strings.Repeat("\n", 300), strings.Repeat(" ", 255)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := sanitizeNotifyText(c.in)
			if got != c.want {
				t.Fatalf("got %d runes (valid=%v), want %d", utf8.RuneCountInString(got), utf8.ValidString(got), utf8.RuneCountInString(c.want))
			}
		})
	}
}

func TestClipNotifyPiece_CapIs60Runes(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"short stays", "Hotel Aurora", "Hotel Aurora"},
		{"60 stays", strings.Repeat("a", 60), strings.Repeat("a", 60)},
		{"61 is cut to 60", strings.Repeat("a", 61), strings.Repeat("a", 60)},
		{"300 is cut to 60", strings.Repeat("a", 300), strings.Repeat("a", 60)},
		{"two-byte runes are counted as runes", strings.Repeat("å", 300), strings.Repeat("å", 60)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := clipNotifyPiece(c.in); got != c.want {
				t.Fatalf("got %d runes (valid=%v), want %d", utf8.RuneCountInString(got), utf8.ValidString(got), utf8.RuneCountInString(c.want))
			}
		})
	}
}
