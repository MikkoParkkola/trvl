package cookienotice

import "testing"

// MIK-11522 FU.7: a host spelled in Unicode and the same host spelled in
// punycode are one site, so the notice is said once and the cookie rules treat
// them alike.
func TestAUnicodeHostAndItsPunycodeSpellingAreOneSite(t *testing.T) {
	const punycode = "xn--bcher-kva.de"
	for _, in := range []string{
		"bücher.de",
		"www.bücher.de",
		"www.bücher.de.",
		"www.bücher.de:443",
		punycode,
		"WWW.XN--BCHER-KVA.DE",
	} {
		if got := Site(in); got != punycode {
			t.Errorf("Site(%q) = %q, want %q", in, got, punycode)
		}
	}
}

// A capital non-ASCII letter and its small form are one site (the case is
// folded before the name is encoded), while a letter that would fold to ASCII
// is still kept apart.
func TestCaseOfANonAsciiLetterDoesNotSplitASite(t *testing.T) {
	if a, b := Site("BÜCHER.de"), Site("bücher.de"); a != b || a != "xn--bcher-kva.de" {
		t.Errorf("Site(BÜCHER.de) = %q, Site(bücher.de) = %q, want both xn--bcher-kva.de", a, b)
	}
	// U+0130 (capital dotted I) lower-cases to a plain i in Go's tables.
	if Site("İkea.com") == Site("ikea.com") {
		t.Error("the dotted capital I is the ASCII site ikea.com")
	}
}

// A name that cannot be encoded has no site: it must not fall back to a
// case-folded spelling that could land on an ASCII site.
func TestAHostThatCannotBeEncodedHasNoSite(t *testing.T) {
	for _, in := range []string{"xn--K.com", "www.xn--Kiwi.com"} {
		if got := Site(in); got != "" {
			t.Errorf("Site(%q) = %q, want no site", in, got)
		}
	}
}

// A letter that only looks like an ASCII one is not that letter: the Kelvin
// sign lower-cases to "k", so folding case before the name is made ASCII would
// turn "Kiwi.com" spelled with it into kiwi.com and let it take that site's
// cookies. It is a site of its own.
func TestALookalikeLetterIsNotTheAsciiSite(t *testing.T) {
	const kelvin = "K"
	for _, in := range []string{kelvin + "iwi.com", "www." + kelvin + "iwi.com"} {
		got := Site(in)
		if got == "kiwi.com" {
			t.Errorf("Site(%q) = %q, the ASCII site", in, got)
		}
		if got == "" {
			t.Errorf("Site(%q) is empty", in)
		}
	}
	if Site(kelvin+"iwi.com") == Site("kiwi.com") {
		t.Error("the Kelvin spelling and the ASCII spelling are one site")
	}
}
