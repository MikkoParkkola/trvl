package flights

import (
	"context"
	"encoding/json"
	"errors"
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

// rpcBodyAsPage turns a saved RPC flight answer into the results page that
// carries the same rows (MIK-11488), so tests written against RPC answers keep
// testing the same behaviour on the page route. A body that is not a flight
// answer comes back unchanged.
func rpcBodyAsPage(body []byte) []byte {
	inner, err := batchexec.DecodeFlightResponse(body)
	if err != nil {
		return body
	}
	data, err := json.Marshal(inner)
	if err != nil {
		return body
	}
	return []byte(`<html><script>AF_initDataCallback({key: 'ds:1', hash: '2', data:` + string(data) + `, sideChannel: {}});</script></html>`)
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
		opts := SearchOptions{ReturnDate: "2026-05-22", afklmNewProvider: noAFKLM}
		_, _ = SearchFlightsWithClient(context.Background(), g.start(t), "AMS", "PRG", "2026-05-15", opts)
		if p, r := g.pages.Load(), g.rpc.Load(); p != 1 || r != 0 {
			t.Fatalf("HTTP %d: page requests %d, RPC requests %d; want 1 and 0", status, p, r)
		}
	}
}

// Route A (lead, 2026-12-20): a served round trip asks the native round-trip
// page first, then the two one-way pages, one after another, and no RPC. The
// native rows survive, labelled as native round-trip fares.
func TestRoundTripAsksNativePageFirstThenTwoOneWays(t *testing.T) {
	page, _ := livePage(t)
	g := &googleStub{status: http.StatusOK, body: page}
	res, _ := SearchFlightsWithClient(context.Background(), g.start(t), "HEL", "NRT", "2026-07-01", SearchOptions{ReturnDate: "2026-07-08", afklmNewProvider: noAFKLM})
	if p, r := g.pages.Load(), g.rpc.Load(); p != 3 || r != 0 {
		t.Fatalf("page requests %d, RPC requests %d; want 3 and 0", p, r)
	}
	var native bool
	for _, st := range res.ProviderStatuses {
		native = native || (st.ID == "native_roundtrip:google_flights" && st.Error == "")
	}
	if !native {
		t.Fatalf("no answered native_roundtrip:google_flights status in %+v", res.ProviderStatuses)
	}
}

// The real captured page (see internal/batchexec/flights_page_test.go for how
// it was captured) decodes to rows that match the request it answered.
func TestRealPageRowsMatchTheRequest(t *testing.T) {
	body, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_bcn.html")
	if err != nil {
		t.Fatal(err)
	}
	page := batchexec.FlightsPage{Shape: batchexec.PageResults, Status: http.StatusOK}
	page.Data = mustPageData(t, body)
	res, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-08", SearchOptions{Currency: "EUR"})
	if err != nil || res.Count < 12 {
		t.Fatalf("decoded %d rows, err %v; want at least 12", res.Count, err)
	}
	for _, f := range res.Flights {
		first, last := f.Legs[0], f.Legs[len(f.Legs)-1]
		if first.DepartureAirport.Code != "AMS" || last.ArrivalAirport.Code != "BCN" ||
			!strings.HasPrefix(first.DepartureTime, "2027-04-08") || f.Currency != "EUR" || f.Price <= 0 {
			t.Fatalf("row does not match the request: %+v", f)
		}
	}
}

// mustPageData runs the saved page through the batchexec classifier, which is
// the only place that extracts ds:1.
func mustPageData(t *testing.T, body []byte) any {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(ts.Close)
	page, err := batchexec.NewTestClient(ts.URL).FetchFlightsPage(context.Background(), batchexec.FlightsPageURL+"?tfs=x")
	if err != nil {
		t.Fatalf("saved page did not classify as results: %v (shape %d)", err, page.Shape)
	}
	return page.Data
}

// A results page carrying Google's ErrorResponse is a refusal: it reads as
// blocked, it is sent once, and while the pause lasts the next search stays
// home and says Google Flights was not asked. Replaces the RPC-era status-13
// test (the numbered rows belonged to GetShoppingResults).
func TestRefusedPageIsBlockedAndPausesFlights(t *testing.T) {
	g := &googleStub{status: http.StatusOK, body: pageRefusalBody}
	c := g.start(t)
	ctx := context.Background()
	opts := SearchOptions{Adults: 1, Currency: "EUR"}

	_, first := searchGoogleFlightsWithClient(ctx, c, "AMS", "HEL", "2026-10-09", opts)
	if reason := models.ReasonOf(first); reason != models.ReasonBlocked || !errors.Is(first, models.ErrRateLimited) {
		t.Fatalf("refused page gave %v with reason %q; want blocked, wrapping the rate-limit sentinel", first, reason)
	}
	_, later := searchGoogleFlightsWithClient(ctx, c, "AMS", "HEL", "2026-10-10", opts)
	if later == nil || !strings.Contains(later.Error(), "not asked") {
		t.Fatalf("search during the pause gave %v; want it to say Google Flights was not asked", later)
	}
	if sent := g.pages.Load(); sent != 1 {
		t.Fatalf("%d pages sent; a refusal and the paused search after it must cost exactly 1", sent)
	}
}

// The saved page with its flight buckets emptied is still a well-formed block:
// Google listing no flights for the route reads as an empty answer, not a
// failure (lead ruling: zero rows in a well-formed block = checked_no_hit).
func TestZeroRowPageIsNoFlights(t *testing.T) {
	body, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_bcn.html")
	if err != nil {
		t.Fatal(err)
	}
	data, ok := mustPageData(t, body).([]any)
	if !ok || len(data) < 4 {
		t.Fatalf("saved page data is not the expected array: %T", data)
	}
	data[2], data[3] = nil, nil
	page := batchexec.FlightsPage{Shape: batchexec.PageResults, Status: http.StatusOK, Data: data}
	res, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-08", SearchOptions{Currency: "EUR"})
	if err != nil || !res.Success || res.Count != 0 {
		t.Fatalf("zero-row page gave %+v, err %v; want a successful empty answer", res, err)
	}
}

// The saved page with its ds:1 block cut out is "Google changed the page": a
// failure naming a possible layout change, never "no flights".
func TestPageWithoutTheBlockIsALayoutFailure(t *testing.T) {
	body, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_bcn.html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(body)
	at := strings.Index(page, "AF_initDataCallback({key: 'ds:1'")
	start := strings.LastIndex(page[:at], "<script")
	end := at + strings.Index(page[at:], "</script>") + len("</script>")
	g := &googleStub{status: http.StatusOK, body: page[:start] + page[end:]}
	res, err := searchGoogleFlightsWithClient(context.Background(), g.start(t), "AMS", "BCN", "2027-04-08", SearchOptions{Currency: "EUR"})
	if err == nil || res.Success || !strings.Contains(err.Error(), "layout changed") {
		t.Fatalf("page without ds:1 gave %+v, err %v; want a layout-change failure", res, err)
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
