package optimizer

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights"
)

// pageAllowed reports whether a search in ctx may send Google's page: the
// page is tried against a closed local port, and only an allowed search
// gets past "not asked" to a refused connection.
func pageAllowed(ctx context.Context) bool {
	_, err := flights.SearchGooglePage(ctx, batchexec.NewTestClient("http://127.0.0.1:1"), "HEL", "BCN", "2026-07-01", flights.SearchOptions{})
	return err != nil && !strings.HasPrefix(err.Error(), "not asked")
}

// Only the candidate built as the baseline gets the action's Google page: a
// candidate with no hack types under another strategy name does not
// (MIK-11488 RT.7, review improvement of #1046).
func TestOnlyTheNamedBaselineGetsThePage(t *testing.T) {
	sweep := flights.WithoutGooglePage(t.Context())
	untagged := &candidate{strategy: "Some future kind"}
	if pageAllowed(searchCtx(untagged, flights.WithGoogleGrant(t.Context()), sweep)) {
		t.Fatal("a candidate with no hack types but another strategy got the page")
	}
	base := &candidate{strategy: baselineStrategy}
	if !pageAllowed(searchCtx(base, flights.WithGoogleGrant(t.Context()), sweep)) {
		t.Fatal("the baseline did not get the page")
	}
}
