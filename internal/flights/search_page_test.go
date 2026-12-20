package flights

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488: Google Flights search reads the public results page. These tests
// build a page whose ds:1 block holds the inner payload of the saved live RPC
// answer, which is the same array the page carries.

// livePage returns a results page built from the saved live answer, and the
// flights the existing parser decodes from that answer.
func livePage(t *testing.T) (string, []models.FlightResult) {
	t.Helper()
	body, err := os.ReadFile("testdata/google_flights_live_oneway.json")
	if err != nil {
		t.Fatal(err)
	}
	inner, err := batchexec.DecodeFlightResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := batchexec.ExtractFlightData(inner)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(inner)
	if err != nil {
		t.Fatal(err)
	}
	page := `<html><script>AF_initDataCallback({key: 'ds:0', hash: '1', data:[1], sideChannel: {}});</script>` +
		`<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:` + string(data) + `, sideChannel: {}});</script></html>`
	return page, parseFlights(raw)
}

// googleStub answers the results page with a fixed status and body, counts
// page requests and RPC requests, and answers every other path with 200.
type googleStub struct {
	pages, rpc atomic.Int32
	status     int
	body       string
}

func (g *googleStub) start(t *testing.T) *batchexec.Client {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/travel/flights":
			g.pages.Add(1)
			w.WriteHeader(g.status)
			_, _ = w.Write([]byte(g.body))
		case strings.Contains(r.URL.Path, "FlightsFrontendService"):
			g.rpc.Add(1)
			w.WriteHeader(http.StatusBadRequest)
		default:
			_, _ = w.Write([]byte("ok"))
		}
	}))
	t.Cleanup(ts.Close)
	c := batchexec.NewTestClient(ts.URL)
	return c
}

// A one-way Google search fetches one results page and no RPC, and decodes
// every row the existing parser would.
func TestGoogleOneWaySearchReadsTheResultsPage(t *testing.T) {
	page, want := livePage(t)
	g := &googleStub{status: http.StatusOK, body: page}
	res, err := searchGoogleFlightsWithClient(context.Background(), g.start(t), "HEL", "NRT", "2026-07-01", SearchOptions{})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if res.Count != len(want) || res.Count == 0 {
		t.Fatalf("decoded %d flights, want %d", res.Count, len(want))
	}
	if p, r := g.pages.Load(), g.rpc.Load(); p != 1 || r != 0 {
		t.Fatalf("page requests %d, RPC requests %d; want 1 and 0", p, r)
	}
}

// A refused outbound page stops the round trip: the inbound page is never
// requested, and no RPC is sent for the native round-trip fare either.
func TestRoundTripStopsAfterARefusedOutboundPage(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests} {
		g := &googleStub{status: status}
		opts := plausRTOpts()
		_, _ = SearchFlightsWithClient(context.Background(), g.start(t), "AMS", "PRG", "2026-05-15", opts)
		if p, r := g.pages.Load(), g.rpc.Load(); p != 1 || r != 0 {
			t.Fatalf("HTTP %d: page requests %d, RPC requests %d; want 1 and 0", status, p, r)
		}
	}
}

// A served round trip fetches one page per leg and no RPC; the dropped native
// Google round-trip fare is stated, not silent.
func TestRoundTripUsesTwoPagesAndStatesTheNativeFareGap(t *testing.T) {
	page, _ := livePage(t)
	g := &googleStub{status: http.StatusOK, body: page}
	res, _ := SearchFlightsWithClient(context.Background(), g.start(t), "HEL", "NRT", "2026-07-01", plausRTOpts())
	if p, r := g.pages.Load(), g.rpc.Load(); p != 2 || r != 0 {
		t.Fatalf("page requests %d, RPC requests %d; want 2 and 0", p, r)
	}
	var stated bool
	for _, st := range res.ProviderStatuses {
		stated = stated || (st.ID == "native_roundtrip:google_flights" && st.FixHintCode == "NOT_ON_PAGE_ROUTE")
	}
	if !stated {
		t.Fatalf("no native_roundtrip:google_flights status with NOT_ON_PAGE_ROUTE in %+v", res.ProviderStatuses)
	}
}

// Filters the page cannot carry are named on the Google status, not dropped
// silently: Status stays ok and FixHintCode is FILTER_UNSUPPORTED.
func TestUnsupportedFiltersAreStatedOnTheGoogleStatus(t *testing.T) {
	page, _ := livePage(t)
	g := &googleStub{status: http.StatusOK, body: page}
	opts := SearchOptions{LessEmissions: true, CheckedBags: 1, ExcludeBasic: true}
	res, _ := SearchFlightsWithClient(context.Background(), g.start(t), "HEL", "NRT", "2026-07-01", opts)
	var google *models.ProviderStatus
	for i := range res.ProviderStatuses {
		if res.ProviderStatuses[i].ID == "google_flights" {
			google = &res.ProviderStatuses[i]
		}
	}
	if google == nil {
		t.Fatal("no google_flights status")
	}
	if google.FixHintCode != "FILTER_UNSUPPORTED" {
		t.Fatalf("FixHintCode = %q, want FILTER_UNSUPPORTED", google.FixHintCode)
	}
	for _, want := range []string{"less emissions", "bags", "basic economy"} {
		if !strings.Contains(strings.ToLower(google.FixHint), want) {
			t.Fatalf("FixHint %q does not name %q", google.FixHint, want)
		}
	}
}

// The page URL carries the search: one-way tfs for the passengers, cabin and
// stop ceiling, and hl, gl and curr.
func TestGooglePageURLCarriesTheSearch(t *testing.T) {
	opts := SearchOptions{Adults: 2, CabinClass: models.Business, MaxStops: models.NonStop, Currency: "EUR"}
	raw := GooglePageURL("AMS", "BCN", "2027-04-08", opts)
	zero := 0
	wantTfs := buildTfs([]tfsSegment{{Origin: "AMS", Dest: "BCN", Date: "2027-04-08", MaxStops: &zero}}, true,
		[]int{tfsPassengerAdult, tfsPassengerAdult}, tfsCabinBusiness)
	for _, want := range []string{"tfs=" + wantTfs, "hl=en", "curr=EUR", "gl="} {
		if !strings.Contains(raw, want) {
			t.Fatalf("URL %q lacks %q", raw, want)
		}
	}
}
