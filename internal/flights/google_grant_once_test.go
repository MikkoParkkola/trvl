package flights

import "testing"

// Minting a grant on a context that already carries one keeps the first: a
// composite that calls two entry points, each minting its grant, still has
// one page for the user action (MIK-11488 RT.7, review improvement of #1046).
func TestAGrantIsMintedOncePerAction(t *testing.T) {
	action := WithGoogleGrant(t.Context())
	again := WithGoogleGrant(WithoutGooglePage(action))
	if grantID(again) == "" || grantID(again) != grantID(action) {
		t.Fatalf("grant ids %q and %q: a nested mint replaced the action's grant", grantID(action), grantID(again))
	}
	if !claimGooglePage(action) {
		t.Fatal("the action could not claim its page")
	}
	if claimGooglePage(WithGoogleGrant(action)) {
		t.Fatal("a nested mint gave the action a second page")
	}
}
