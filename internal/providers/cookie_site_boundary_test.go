package providers

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/browserutils/kooky"

	"github.com/MikkoParkkola/trvl/internal/cookies"
)

// storeWithSeveralCoUkSites is a browser store holding cookies for two
// registrable sites under one public suffix (booking.co.uk and other.co.uk), a
// cookie for the suffix itself, and two addresses that share their last two
// octets.
func storeWithSeveralCoUkSites() kooky.Cookies {
	expires := time.Now().Add(time.Hour)
	mk := func(name, domain string) *kooky.Cookie {
		return &kooky.Cookie{Cookie: http.Cookie{Name: name, Value: "v", Domain: domain, Path: "/", Expires: expires}}
	}
	return kooky.Cookies{
		mk("booking-session", ".booking.co.uk"),
		mk("other-session", ".other.co.uk"),
		mk("lookalike", ".evilbooking.co.uk"),
		mk("suffix-wide", ".co.uk"),
		mk("lan-a", "192.168.1.5"),
		mk("lan-b", "10.168.1.5"),
		mk("local", "localhost"),
		mk("tenant-a", ".foo.github.io"),
		mk("tenant-b", ".bar.github.io"),
		mk("apex", "github.io"),
	}
}

// domainsPassing applies filters to the store the way a store read does.
func domainsPassing(store kooky.Cookies, filters ...kooky.Filter) []string {
	var domains []string
next:
	for _, c := range store {
		for _, f := range filters {
			if f != nil && !f.Filter(c) {
				continue next
			}
		}
		domains = append(domains, c.Domain)
	}
	return domains
}

// MIK-11522 FU.6: a read for one co.uk site must not take the cookies of other
// co.uk sites out of the browser store. The filter used to be the last two
// labels of the host ("co.uk"), the public suffix itself, so every co.uk
// cookie in the store was read (and decrypted) for a booking.co.uk request.
func TestAReadForOneCoUkSiteHandsBackNoOtherSitesCookies(t *testing.T) {
	t.Setenv("TRVL_ALLOW_BROWSER_COOKIES", "1")
	t.Setenv(cookies.DisableEnv, "")
	var handedBack []string
	old := readCookies
	readCookies = func(_ context.Context, filters ...kooky.Filter) (kooky.Cookies, error) {
		var out kooky.Cookies
		for _, c := range storeWithSeveralCoUkSites() {
			if len(domainsPassing(kooky.Cookies{c}, filters...)) == 1 {
				out = append(out, c)
				handedBack = append(handedBack, c.Domain)
			}
		}
		return out, nil
	}
	t.Cleanup(func() { readCookies = old })

	_, _, _ = browserCookiesForURLWithOutcome("https://www.booking.co.uk/search")

	joined := strings.Join(handedBack, ",")
	if !strings.Contains(joined, ".booking.co.uk") {
		t.Fatalf("the read handed back %q; the booking.co.uk cookie must be among them", joined)
	}
	for _, domain := range handedBack {
		if domain != ".booking.co.uk" {
			t.Errorf("a read for booking.co.uk handed back a cookie of %q", domain)
		}
	}
}

// The same filter serves every store read (the outcome read and the direct
// read, with and without a browser hint), so one table covers them all.
func TestTheStoreFilterOfASiteTakesThatSiteOnly(t *testing.T) {
	cases := []struct {
		host string
		want []string
	}{
		{"www.booking.co.uk", []string{".booking.co.uk"}},
		{"booking.co.uk", []string{".booking.co.uk"}},
		{"api.other.co.uk", []string{".other.co.uk"}},
		{"192.168.1.5", []string{"192.168.1.5"}},
		{"localhost", []string{"localhost"}},
		// A private suffix: each tenant is its own site, and the apex is no
		// site at all.
		{"foo.github.io", []string{".foo.github.io"}},
		{"www.foo.github.io", []string{".foo.github.io"}},
		{"github.io", nil},
		// A host that is itself a public suffix has no site of its own: no
		// cookie is taken, rather than every cookie under the suffix.
		{"co.uk", nil},
		{"", nil},
	}
	for _, tc := range cases {
		got := domainsPassing(storeWithSeveralCoUkSites(), kooky.Valid, cookieStoreFilter(tc.host))
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("filter for %q passes %v, want %v", tc.host, got, tc.want)
		}
	}
}

// The consent check shares the rule: a provider whose endpoint the user
// approved on one co.uk site must not get the browser's cookies read and sent
// for a preflight address on another co.uk site. With the site taken as
// "co.uk", any co.uk host counted as the same site.
func TestAProviderOnOneCoUkSiteDoesNotPermitCookiesForAnotherCoUkSite(t *testing.T) {
	cfg := &ProviderConfig{Endpoint: "https://api.booking.co.uk/v1/search"}
	if !cookieTargetPermitted(cfg, "https://www.booking.co.uk/preflight") {
		t.Error("a preflight on the endpoint's own site must stay permitted")
	}
	if cookieTargetPermitted(cfg, "https://www.other.co.uk/preflight") {
		t.Error("a preflight on another co.uk site was permitted to carry the cookies")
	}
}
