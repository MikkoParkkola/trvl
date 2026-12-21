package cookies

import "testing"

// MIK-11522 FU.7: the site key is held to the same ASCII rule as the target:
// a Kelvin-spelled key is not the ASCII site, and the target's own Kelvin
// spelling is not the ASCII host.
func TestIsHTTPSOnSiteKeepsTheKelvinSignApartFromK(t *testing.T) {
	if IsHTTPSOnSite("https://www.kiwi.com/", "Kiwi.com") {
		t.Error("a Kelvin-spelled site key matched the ASCII host")
	}
	if IsHTTPSOnSite("https://www.Kiwi.com/", "kiwi.com") {
		t.Error("a Kelvin-spelled host matched the ASCII site")
	}
	if !IsHTTPSOnSite("https://WWW.Kiwi.COM/", "Kiwi.com") {
		t.Error("ASCII case differences must still match")
	}
}
