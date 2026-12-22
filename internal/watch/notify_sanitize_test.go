package watch

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// MIK-11546: the notification text sanitiser and the piece clip. Every
// expectation here is a literal written in this file; none is computed by the
// code under test. The file holds only ASCII: each special character is built
// with cp, so no invisible character sits in the source.

func cp(r rune) string { return string(r) }

func TestSanitizeNotifyText_Literal(t *testing.T) {
	nbsp, inverted := cp(0xa0), cp(0xa1)
	accents := cp(0xe9) + cp(0xfc) + cp(0x4e2d)
	cases := []struct{ name, in, want string }{
		{"plain", "plain text", "plain text"},
		{"empty", "", ""},
		{"nul", "a\x00b", "a b"},
		{"tab", "a\tb", "a b"},
		{"lf", "a\nb", "a b"},
		{"crlf is two spaces", "a\r\nb", "a  b"},
		{"first C0", "a\x01b", "a b"},
		{"last C0", "a\x1fb", "a b"},
		{"space stays", "a b", "a b"},
		{"tilde stays", "a~b", "a~b"},
		{"DEL", "a\x7fb", "a b"},
		{"first C1", "a" + cp(0x80) + "b", "a b"},
		{"NEL (C1)", "a" + cp(0x85) + "b", "a b"},
		{"last C1", "a" + cp(0x9f) + "b", "a b"},
		{"no-break space stays", "a" + nbsp + "b", "a" + nbsp + "b"},
		{"first after C1 stays", "a" + inverted + "b", "a" + inverted + "b"},
		{"bidi 202A", "a" + cp(0x202a) + "b", "a b"},
		{"bidi 202B", "a" + cp(0x202b) + "b", "a b"},
		{"bidi 202C", "a" + cp(0x202c) + "b", "a b"},
		{"bidi 202D", "a" + cp(0x202d) + "b", "a b"},
		{"bidi 202E", "a" + cp(0x202e) + "b", "a b"},
		{"bidi 2066", "a" + cp(0x2066) + "b", "a b"},
		{"bidi 2067", "a" + cp(0x2067) + "b", "a b"},
		{"bidi 2068", "a" + cp(0x2068) + "b", "a b"},
		{"bidi 2069", "a" + cp(0x2069) + "b", "a b"},
		{"accents and CJK stay", accents, accents},
		{"invalid UTF-8 becomes the replacement character", "a\xffb", "a" + cp(0xfffd) + "b"},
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
	cjk := cp(0x4e2d)
	cases := []struct{ name, in, want string }{
		{"255 stays", strings.Repeat("a", 255), strings.Repeat("a", 255)},
		{"256 is cut to 255", strings.Repeat("a", 256), strings.Repeat("a", 255)},
		{"300 is cut to 255", strings.Repeat("a", 300), strings.Repeat("a", 255)},
		{"three-byte runes are counted as runes", strings.Repeat(cjk, 300), strings.Repeat(cjk, 255)},
		{"supplementary runes count as two units", strings.Repeat(cp(0x1f3e8), 300), strings.Repeat(cp(0x1f3e8), 127)},
		{"a supplementary rune is never split", strings.Repeat("a", 254) + cp(0x1f3e8), strings.Repeat("a", 254)},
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
	ring := cp(0xe5)
	cases := []struct{ name, in, want string }{
		{"short stays", "Hotel Aurora", "Hotel Aurora"},
		{"60 stays", strings.Repeat("a", 60), strings.Repeat("a", 60)},
		{"61 is cut to 60", strings.Repeat("a", 61), strings.Repeat("a", 60)},
		{"300 is cut to 60", strings.Repeat("a", 300), strings.Repeat("a", 60)},
		{"two-byte runes are counted as runes", strings.Repeat(ring, 300), strings.Repeat(ring, 60)},
		{"supplementary runes count as two units", strings.Repeat(cp(0x1f3e8), 300), strings.Repeat(cp(0x1f3e8), 30)},
		{"a supplementary rune is never split", strings.Repeat("a", 59) + cp(0x1f3e8), strings.Repeat("a", 59)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := clipNotifyPiece(c.in); got != c.want {
				t.Fatalf("got %d runes (valid=%v), want %d", utf8.RuneCountInString(got), utf8.ValidString(got), utf8.RuneCountInString(c.want))
			}
		})
	}
}
