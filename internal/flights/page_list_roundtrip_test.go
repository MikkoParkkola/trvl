package flights

import (
	"context"
	"strings"
	"testing"
)

// A round-trip pair of a typed list takes its Google fares from the list
// page through the native round-trip path: the fares keep the whole-list
// warning, the pair's status is the list page's, and a pair with no row is
// skipped with the agreed note, never answered with zero (MIK-11488 M1).
func TestRoundTripPairReadsTheListPage(t *testing.T) {
	stubRate(t, 1)
	rows, err := decodeListPage(p2Page(t, p2Row("AMS>BCN@2027,2,10", "133", eurToken)), p2From, p2To, "2027-02-10", p2Opts)
	if err != nil {
		t.Fatal(err)
	}
	page := &listPage{date: "2027-02-10", returnDate: "2027-02-17", url: "list-page-url", rows: rows}
	ctx := context.WithValue(withNotPrimary(WithGoogleGrant(t.Context())), listPageKey{}, page)

	fares, sts := searchGoogleNativeRoundTrip(ctx, nil, "AMS", "BCN", "2027-02-10", "2027-02-17", p2Opts, "EUR")
	if len(fares) != 1 || len(sts) != 1 || sts[0].Results != 1 {
		t.Fatalf("AMS-BCN: %d fares, statuses %+v", len(fares), sts)
	}
	if w := strings.Join(fares[0].Warnings, ";"); !strings.Contains(w, listWholeTripWarning) {
		t.Errorf("round-trip list fare warnings %q lack the whole-list warning", w)
	}
	if fares[0].BookingURL != "list-page-url" {
		t.Errorf("round-trip list fare links to %q, want the list page", fares[0].BookingURL)
	}
	_, sts = searchGoogleNativeRoundTrip(ctx, nil, "AMS", "GRO", "2027-02-10", "2027-02-17", p2Opts, "EUR")
	if len(sts) != 1 || sts[0].Status != "skipped" || sts[0].Error != errNoListRow.Error() {
		t.Errorf("AMS-GRO status %+v, want skipped with %q", sts, errNoListRow)
	}
}
