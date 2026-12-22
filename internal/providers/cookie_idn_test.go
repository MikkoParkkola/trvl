package providers

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/browserutils/kooky"
)

// MIK-11522 FU.7: the Unicode and the punycode spelling of a host are one site
// for the store filter. A letter that lower-cases to an ASCII one (the Kelvin
// sign for k) does not become that ASCII site, in the filter or in the consent
// check.
func storeWithIDNSites() kooky.Cookies {
	expires := time.Now().Add(time.Hour)
	var store kooky.Cookies
	for _, domain := range []string{".xn--bcher-kva.de", ".kiwi.com", ".Kiwi.com"} {
		store = append(store, &kooky.Cookie{Cookie: http.Cookie{Name: "c", Value: "v", Domain: domain, Path: "/", Expires: expires}})
	}
	return store
}

func TestTheStoreFilterReadsAUnicodeHostAsItsPunycodeSite(t *testing.T) {
	for _, host := range []string{"www.bücher.de", "bücher.de", "www.xn--bcher-kva.de"} {
		got := domainsPassing(storeWithIDNSites(), kooky.Valid, cookieStoreFilter(host))
		if strings.Join(got, ",") != ".xn--bcher-kva.de" {
			t.Errorf("filter for %q passes %v, want [.xn--bcher-kva.de]", host, got)
		}
	}
}

func TestTheStoreFilterKeepsAKelvinSpellingApartFromTheAsciiSite(t *testing.T) {
	ascii := domainsPassing(storeWithIDNSites(), kooky.Valid, cookieStoreFilter("www.kiwi.com"))
	if strings.Join(ascii, ",") != ".kiwi.com" {
		t.Errorf("filter for www.kiwi.com passes %v, want [.kiwi.com] only", ascii)
	}
	// Not through kooky.Valid: a store entry with a non-ASCII domain fails that
	// check by itself, which would hide what the filter does.
	kelvin := domainsPassing(storeWithIDNSites(), cookieStoreFilter("www.Kiwi.com"))
	if strings.Join(kelvin, ",") != ".Kiwi.com" {
		t.Errorf("filter for the Kelvin spelling passes %v, want only its own cookie", kelvin)
	}
}

func TestAKelvinSpellingIsNotPermittedByTheAsciiSitesProvider(t *testing.T) {
	cfg := &ProviderConfig{Endpoint: "https://api.kiwi.com/v1/search"}
	if !cookieTargetPermitted(cfg, "https://www.kiwi.com/preflight") {
		t.Error("the endpoint's own site was refused")
	}
	if cookieTargetPermitted(cfg, "https://www.Kiwi.com/preflight") {
		t.Error("the Kelvin spelling was allowed to carry the cookies")
	}
}

func TestAPunycodeProviderStillRefusesANonAsciiTarget(t *testing.T) {
	// The consent check refuses every non-ASCII target host by design; the
	// punycode spelling of the same site is the one that passes.
	cfg := &ProviderConfig{Endpoint: "https://api.xn--bcher-kva.de/v1/search"}
	if !cookieTargetPermitted(cfg, "https://www.xn--bcher-kva.de/preflight") {
		t.Error("the punycode spelling of the endpoint's own site was refused")
	}
	if cookieTargetPermitted(cfg, "https://www.bücher.de/preflight") {
		t.Error("a non-ASCII target host was allowed to carry the cookies")
	}
}

func TestAKelvinLocalEndpointDoesNotPermitTheAsciiLocalName(t *testing.T) {
	cfg := &ProviderConfig{Endpoint: "http://Kiwi.localhost:8080/v1"}
	if cookieTargetPermitted(cfg, "http://kiwi.localhost:8080/preflight") {
		t.Error("a Kelvin local endpoint approved the ASCII local name")
	}
	if cookieTargetPermitted(&ProviderConfig{Endpoint: "http://kiwi.localhost:8080/v1"}, "http://Kiwi.localhost:8080/preflight") {
		t.Error("an ASCII local endpoint approved the Kelvin spelling")
	}
	if !cookieTargetPermitted(&ProviderConfig{Endpoint: "http://Kiwi.Localhost:8080/v1"}, "http://kiwi.localhost:8080/preflight") {
		t.Error("ASCII case differences between local names must still match")
	}
}

func TestAnEndpointWithNoSiteConsentsToNothing(t *testing.T) {
	for _, endpoint := range []string{"https://xn--K.com/v1", "https:///v1", ""} {
		cfg := &ProviderConfig{Endpoint: endpoint}
		if got := providerCookieSite(cfg); got != "" {
			t.Errorf("providerCookieSite(%q) = %q, want no site", endpoint, got)
		}
		if cookieTargetPermitted(cfg, "https://www.kiwi.com/preflight") {
			t.Errorf("endpoint %q with no site permitted a target", endpoint)
		}
	}
}

func TestAKelvinEndpointIsNotTheAsciiSite(t *testing.T) {
	cfg := &ProviderConfig{Endpoint: "https://api.Kiwi.com/v1/search"}
	if got := providerCookieSite(cfg); got == "kiwi.com" {
		t.Errorf("a Kelvin endpoint was consented as %q", got)
	}
	if cookieTargetPermitted(cfg, "https://www.kiwi.com/preflight") {
		t.Error("consent for a Kelvin endpoint reached the ASCII site")
	}
}
