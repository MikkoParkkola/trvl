package flights

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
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
	page := `<html>` + rowsEcho(inner) +
		`<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:` + string(data) + `, sideChannel: {}});</script></html>`
	return page, parseFlights(raw)
}

// liveRoundTripPage is livePage as Google's native round-trip page for
// BER-BCN out 2026-08-18, back 2026-08-25: its ds:0 echoes both segments, as
// the captured round-trip page does.
func liveRoundTripPage(t *testing.T) string {
	t.Helper()
	page, _ := livePage(t)
	at := strings.Index(page, "<script>AF_initDataCallback({key: 'ds:1'")
	echo := echoBlock(t, [3]string{"BER", "BCN", "2026-08-18"}, [3]string{"BCN", "BER", "2026-08-25"})
	return `<html>` + echo + page[at:]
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
	return []byte(`<html>` + rowsEcho(inner) + `<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:` + string(data) + `, sideChannel: {}});</script></html>`)
}

// rowsEcho is the ds:0 echo of the one-way search a saved answer's rows
// belong to (the first row's origin, destination and day), so a page built
// from it confirms that search and no other. "" when the rows cannot be read.
func rowsEcho(inner any) string {
	raw, err := batchexec.ExtractFlightData(inner)
	if err != nil {
		return ""
	}
	rows := parseFlights(raw)
	if len(rows) == 0 || len(rows[0].Legs) == 0 {
		return ""
	}
	legs := rows[0].Legs
	day, _ := legDepartDate(legs[0])
	echo, err := json.Marshal(echoQuery([3]string{legs[0].DepartureAirport.Code, legs[len(legs)-1].ArrivalAirport.Code, day}))
	if err != nil {
		return ""
	}
	return `<script>AF_initDataCallback({key: 'ds:0', hash: '1', data:` + string(echo) + `, sideChannel: {}});</script>`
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
	res, err := searchGoogleFlightsWithClient(context.Background(), g.start(t), "BER", "BCN", "2026-08-18", SearchOptions{})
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
		_, _ = SearchFlightsWithClient(WithGoogleGrant(context.Background()), g.start(t), "AMS", "PRG", "2026-05-15", opts)
		if p, r := g.pages.Load(), g.rpc.Load(); p != 1 || r != 0 {
			t.Fatalf("HTTP %d: page requests %d, RPC requests %d; want 1 and 0", status, p, r)
		}
	}
}

// seqGoogle answers results-page requests in order from statuses (200 serves
// body) and keeps each request's decoded tfs, so a test can read which
// itinerary was asked for and when.
type seqGoogle struct {
	mu       sync.Mutex
	statuses []int
	body     string
	bodies   []string // when set, the n-th request gets bodies[n] instead of body
	tfs      [][]byte
	rpc      atomic.Int32
}

func (g *seqGoogle) start(t *testing.T) *batchexec.Client {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/travel/flights" {
			if strings.Contains(r.URL.Path, "FlightsFrontendService") {
				g.rpc.Add(1)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte("ok"))
			return
		}
		raw, _ := base64.RawURLEncoding.DecodeString(r.URL.Query().Get("tfs"))
		g.mu.Lock()
		n := len(g.tfs)
		g.tfs = append(g.tfs, raw)
		g.mu.Unlock()
		status := http.StatusInternalServerError
		if n < len(g.statuses) {
			status = g.statuses[n]
		}
		w.WriteHeader(status)
		if status == http.StatusOK {
			body := g.body
			if n < len(g.bodies) {
				body = g.bodies[n]
			}
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(ts.Close)
	return batchexec.NewTestClient(ts.URL)
}

// Round trip: exactly one Google request, its own round-trip page, and no RPC call.
func TestRoundTripAsksOnlyTheNativePage(t *testing.T) {
	page, _ := livePage(t)
	g := &seqGoogle{statuses: []int{200, 200, 500}, body: page, bodies: []string{liveRoundTripPage(t)}}
	res, _ := SearchFlightsWithClient(WithGoogleGrant(context.Background()), g.start(t), "BER", "BCN", "2026-08-18", SearchOptions{ReturnDate: "2026-08-25", afklmNewProvider: noAFKLM})
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.tfs) != 1 || g.rpc.Load() != 0 {
		t.Fatalf("page requests %d, RPC requests %d; want 1 and 0", len(g.tfs), g.rpc.Load())
	}
	native := g.tfs[0]
	if !bytes.Contains(native, []byte("2026-08-18")) || !bytes.Contains(native, []byte("2026-08-25")) {
		t.Errorf("first page is not the native round trip: %q", native)
	}
	var kept int
	for _, f := range res.Flights {
		if slices.Contains(f.Warnings, googleNativeRoundTripWarning) {
			kept++
		}
	}
	if kept == 0 {
		t.Fatalf("native round-trip rows lost: %d flights", len(res.Flights))
	}
}

// The real captured page (see internal/batchexec/flights_page_test.go for how
// it was captured) decodes to rows that match the request it answered.
func TestRealPageRowsMatchTheRequest(t *testing.T) {
	body, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_bcn.html")
	if err != nil {
		t.Fatal(err)
	}
	page := mustPage(t, body)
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
	return mustPage(t, body).Data
}

// mustPage classifies a saved page and returns all of it, the ds:0 echo
// included.
func mustPage(t *testing.T, body []byte) batchexec.FlightsPage {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	t.Cleanup(ts.Close)
	page, err := batchexec.NewTestClient(ts.URL).FetchFlightsPage(context.Background(), batchexec.FlightsPageURL+"?tfs=x")
	if err != nil {
		t.Fatalf("saved page did not classify as results: %v (shape %d)", err, page.Shape)
	}
	return page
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
// failure (zero rows in a well-formed block = checked_no_hit).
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
	page := batchexec.FlightsPage{Shape: batchexec.PageResults, Status: http.StatusOK, Data: data, Query: mustPage(t, body).Query}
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
	res, _ := SearchFlightsWithClient(WithGoogleGrant(context.Background()), g.start(t), "BER", "BCN", "2026-08-18", opts)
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
	wantTfs := buildTfs([]tfsSegment{{Origins: []string{"AMS"}, Dests: []string{"BCN"}, Date: "2027-04-08", MaxStops: &zero}}, true,
		[]int{tfsPassengerAdult, tfsPassengerAdult}, tfsCabinBusiness)
	for _, want := range []string{"tfs=" + wantTfs, "hl=en", "curr=EUR", "gl="} {
		if !strings.Contains(raw, want) {
			t.Fatalf("URL %q lacks %q", raw, want)
		}
	}
}

// The native round-trip fares get the local filters too: the page applied
// none of them, so a price ceiling below every fare leaves no native row.
func TestNativeRoundTripFaresAreFilteredLocally(t *testing.T) {
	page := liveRoundTripPage(t)
	g := &googleStub{status: http.StatusOK, body: page}
	opts := SearchOptions{MaxPrice: 1}
	native, _ := searchGoogleNativeRoundTrip(WithGoogleGrant(context.Background()), g.start(t), "BER", "BCN", "2026-08-18", "2026-08-25", opts, "")
	if len(native) != 0 {
		t.Fatalf("%d native fares passed a price ceiling of 1", len(native))
	}
	if all, _ := searchGoogleNativeRoundTrip(WithGoogleGrant(context.Background()), g.start(t), "BER", "BCN", "2026-08-18", "2026-08-25", SearchOptions{}, ""); len(all) == 0 {
		t.Fatal("no native fares without a filter; the test proves nothing")
	}
}

// Filters trvl applies itself are stated as such, and an empty filtered answer
// gives Google's row count before filtering (MIK-11488).
func TestLocallyAppliedFiltersAreStated(t *testing.T) {
	_, rows := livePage(t)
	code, hint := pageFilterNote(SearchOptions{MaxPrice: 1, MaxDuration: 60, Airlines: []string{"AY"}}, rows)
	if code != models.FixHintFilterAppliedLocally {
		t.Fatalf("code = %q, want %q", code, models.FixHintFilterAppliedLocally)
	}
	for _, want := range []string{"applied by trvl to the rows Google returned, not by Google", "price", "duration", fmt.Sprintf("Google returned %d rows before filtering", len(rows))} {
		if !strings.Contains(hint, want) {
			t.Fatalf("hint %q lacks %q", hint, want)
		}
	}
	if code, hint := pageFilterNote(SearchOptions{}, rows); code != "" || hint != "" {
		t.Fatalf("no filters gave a note: %q %q", code, hint)
	}
}

// A price limit compared with rows in another currency than the ranking one
// says nothing about them, so no before-filtering count is given then
// (MIK-11533).
func TestPageFilterNoteGivesNoCountForRowsInAnotherCurrency(t *testing.T) {
	rows := []models.FlightResult{{Price: 150, Currency: "USD"}}
	_, hint := pageFilterNote(SearchOptions{MaxPrice: 100, RankingCurrency: "EUR"}, rows)
	if strings.Contains(hint, "before filtering") {
		t.Errorf("hint %q counts rows a limit in EUR was compared with in USD", hint)
	}
	_, hint = pageFilterNote(SearchOptions{MaxPrice: 100, RankingCurrency: "USD"}, rows)
	if !strings.Contains(hint, "Google returned 1 rows before filtering") {
		t.Errorf("hint %q, want the count when the rows are in the ranking currency", hint)
	}
}

// A prefetch warm asks Google nothing (the page is not cached, so a warm would
// only spend page requests); the user's real search afterwards asks Google
// itself and carries its rows (MIK-11488).
func TestPrefetchWarmSkipsGoogleAndTheRealSearchStillAsks(t *testing.T) {
	page, _ := livePage(t)
	g := &googleStub{status: http.StatusOK, body: page}
	c := g.start(t)
	targets := []flightPrefetchTarget{{origin: "BER", destination: "BCN", date: "2026-08-18"}}
	runFlightPrefetch(context.Background(), c, targets, SearchOptions{NoHacks: true, afklmNewProvider: noAFKLM})
	if got := g.pages.Load(); got != 0 {
		t.Fatalf("a prefetch warm sent %d Google page requests, want 0", got)
	}
	res, _ := SearchFlightsWithClient(WithGoogleGrant(context.Background()), c, "BER", "BCN", "2026-08-18", SearchOptions{NoHacks: true, afklmNewProvider: noAFKLM})
	var google int
	for _, f := range res.Flights {
		if f.Provider == "google_flights" || slices.ContainsFunc(f.Sources, func(s models.PriceSource) bool { return s.Provider == "google_flights" }) {
			google++
		}
	}
	if g.pages.Load() != 1 || google == 0 {
		t.Fatalf("real search after the warm: %d page requests, %d Google rows; want 1 and some", g.pages.Load(), google)
	}
}

// A warm (which skips Google) and a foreground search for the same query never
// share an in-flight call: the prefetch flag is part of the singleflight key
// (callerFlagsKey). Run side by side, the foreground result still carries
// Google rows.
func TestOverlappingWarmAndForegroundSearchDoNotShare(t *testing.T) {
	opts := SearchOptions{NoHacks: true, afklmNewProvider: noAFKLM}
	page, _ := livePage(t)
	g := &googleStub{status: http.StatusOK, body: page}
	c := g.start(t)
	warmCtx := context.WithValue(context.Background(), prefetchCtxKey{}, struct{}{})
	if flightQueryKey(warmCtx, c, "BER", "BCN", "2026-08-18", opts) == flightQueryKey(context.Background(), c, "BER", "BCN", "2026-08-18", opts) {
		t.Fatal("a warm and a foreground search share one singleflight key")
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _ = SearchFlightsWithClient(warmCtx, c, "BER", "BCN", "2026-08-18", opts)
	}()
	res, _ := SearchFlightsWithClient(WithGoogleGrant(context.Background()), c, "BER", "BCN", "2026-08-18", opts)
	wg.Wait()
	var google int
	for _, f := range res.Flights {
		if f.Provider == "google_flights" || slices.ContainsFunc(f.Sources, func(s models.PriceSource) bool { return s.Provider == "google_flights" }) {
			google++
		}
	}
	if google == 0 {
		t.Fatal("the foreground search beside a warm carries no Google rows")
	}
}

// With no currency asked, the page URL names no market, so Google picks it
// from the connection as the RPC route did (no US default).
func TestGooglePageURLWithoutCurrencyNamesNoMarket(t *testing.T) {
	raw := GooglePageURL("AMS", "BCN", "2027-04-08", SearchOptions{})
	if strings.Contains(raw, "gl=") || strings.Contains(raw, "curr=") {
		t.Fatalf("URL %q names a market or currency nobody asked for", raw)
	}
}

// A plain HTTP 403 on the page keeps the typed blocked reason it had on the
// RPC route, rather than an untyped "unexpected status".
func TestPlainForbiddenPageIsBlocked(t *testing.T) {
	g := &googleStub{status: http.StatusForbidden}
	_, err := searchGoogleFlightsWithClient(context.Background(), g.start(t), "AMS", "BCN", "2027-04-08", SearchOptions{})
	if reason := models.ReasonOf(err); reason != models.ReasonBlocked {
		t.Fatalf("403 page gave %v with reason %q; want blocked", err, reason)
	}
}

// A bucket whose first entry is not the row list is a layout change, not an
// empty answer.
func TestMalformedRowContainerIsALayoutFailure(t *testing.T) {
	data := []any{nil, nil, []any{"not rows"}, nil}
	page := batchexec.FlightsPage{Shape: batchexec.PageResults, Status: http.StatusOK, Data: data}
	res, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-08", SearchOptions{})
	if err == nil || res.Success || !strings.Contains(err.Error(), "layout changed") {
		t.Fatalf("malformed bucket gave %+v, err %v; want a layout-change failure", res, err)
	}
}

// More travellers than Google books fails before any request is sent.
func TestTooManyPassengersSendsNothing(t *testing.T) {
	g := &googleStub{status: http.StatusOK}
	_, err := searchGoogleFlightsWithClient(context.Background(), g.start(t), "AMS", "BCN", "2027-04-08", SearchOptions{Adults: 1 << 30})
	if err == nil || g.pages.Load() != 0 {
		t.Fatalf("huge passenger count gave %v after %d pages; want an error and no request", err, g.pages.Load())
	}
}
