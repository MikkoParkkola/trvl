package flights

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488 RT.2: the whole round-trip path offline (page parse, merge with
// a Skiplagged stand-in shaped like the live day-1 answer, plausibility, the
// 12-row cap, output). Google's 12 native rows go in; the test reports how
// many come out, and requires that none is lost unsaid.
func TestRoundTripKeepsOrNamesGoogleRows(t *testing.T) {
	for _, base := range []float64{171, 40} { // 40: every stand-in row beats every Google row
		t.Run("", func(t *testing.T) { roundTripGoogleRows(t, base) })
	}
}

func roundTripGoogleRows(t *testing.T, base float64) {
	page, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_bcn_rt.html")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/travel/flights" {
			_, _ = w.Write(page)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	prev := searchSkiplaggedNativeRT
	t.Cleanup(func() { searchSkiplaggedNativeRT = prev })
	searchSkiplaggedNativeRT = func(context.Context, *batchexec.Client, string, string, string, string, SearchOptions, string) ([]models.FlightResult, []models.ProviderStatus) {
		var rows []models.FlightResult
		for i := 0; i < 12; i++ {
			rows = append(rows, models.FlightResult{Provider: "skiplagged", Price: base + float64(3*i), Currency: "USD", FareType: "round_trip", Stops: 1,
				Legs: []models.FlightLeg{
					{DepartureAirport: models.AirportInfo{Code: "AMS"}, ArrivalAirport: models.AirportInfo{Code: "BCN"}, DepartureTime: "2027-04-08T07:00", ArrivalTime: "2027-04-08T09:20", Direction: "outbound"},
					{DepartureAirport: models.AirportInfo{Code: "BCN"}, ArrivalAirport: models.AirportInfo{Code: "AMS"}, DepartureTime: "2027-04-15T18:00", ArrivalTime: "2027-04-15T20:20", Direction: "inbound"},
				}})
		}
		return rows, []models.ProviderStatus{{ID: "native_roundtrip:skiplagged", Name: "Skiplagged (native round-trip)", Status: models.StatusOK, Results: len(rows)}}
	}

	res, err := SearchFlightsWithClient(t.Context(), batchexec.NewTestClient(ts.URL), "AMS", "BCN", "2027-04-08", SearchOptions{ReturnDate: "2027-04-15", afklmNewProvider: noAFKLM})
	if err != nil {
		t.Fatalf("round trip: %v", err)
	}
	google := 0
	for _, f := range res.Flights {
		if f.Provider == "google_flights" {
			google++
		}
	}
	t.Logf("12 Google native rows in; out: %d Google, %d total, dropped %v", google, len(res.Flights), res.ImplausibleDropped)
	if google < 12 && !googleLossSaid(res) {
		t.Fatalf("%d of 12 Google rows in the output and nothing says why the rest are missing: %+v", google, res.ProviderStatuses)
	}
	want := fmt.Sprintf("%d of 12 Google round-trip rows left out of the result: 0 failed the plausibility checks, %d were beyond the 12 rows shown", 12-google, 12-google)
	if google < 12 && !strings.Contains(fmt.Sprint(res.ProviderStatuses), want) {
		t.Fatalf("statuses %+v lack the exact count %q", res.ProviderStatuses, want)
	}
}

// googleLossSaid reports the composer note that names Google rows left out,
// and that Google's own status (its filter disclosure) was not overwritten.
func googleLossSaid(res *models.FlightSearchResult) bool {
	said := false
	for _, st := range res.ProviderStatuses {
		if st.ID == "native_roundtrip:google_flights" && st.FixHintCode == models.FixHintRowsLeftOut {
			return false
		}
		if st.FixHintCode == models.FixHintRowsLeftOut && strings.Contains(st.FixHint, "Google round-trip rows left out") {
			said = true
		}
	}
	return said
}

// RT.1: the round trip's savings pass asks Google nothing either: its nested
// searches would otherwise send a second page seconds after the first.
func TestRoundTripSavingsPassAsksGoogleNothing(t *testing.T) {
	page, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_bcn_rt.html")
	if err != nil {
		t.Fatal(err)
	}
	var pages atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/travel/flights" {
			pages.Add(1)
			_, _ = w.Write(page)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	client := batchexec.NewTestClient(ts.URL)
	prev := composeHackSaving
	t.Cleanup(func() { composeHackSaving = prev })
	var ran atomic.Bool
	composeHackSaving = func(ctx context.Context, req HackComposeRequest) *models.HackSaving {
		ran.Store(true)
		_, _ = SearchFlightsWithClient(ctx, client, req.Origin, req.Destination, "2027-04-09", SearchOptions{afklmNewProvider: noAFKLM})
		return nil
	}
	_, _ = SearchFlightsWithClient(t.Context(), client, "AMS", "BCN", "2027-04-08", SearchOptions{ReturnDate: "2027-04-15", afklmNewProvider: noAFKLM})
	if !ran.Load() {
		t.Fatal("the savings pass did not run, so the test checks nothing")
	}
	if n := pages.Load(); n != 1 {
		t.Fatalf("round trip with its savings pass sent %d Google pages, want 1", n)
	}
}

// RT.1: a shared search's pass context keeps the round-trip leg marker, so a
// memoized leg still skips Google.
func TestPassContextKeepsTheLegMarker(t *testing.T) {
	if !inRoundTripLeg(withCallerFlags(withRoundTripLeg(context.Background()), context.Background())) {
		t.Fatal("the pass context lost the round-trip leg marker")
	}
}

// MIK-11488 RT.1: a round-trip search sends ONE Google page request, the
// native round-trip page. Two pages seconds apart were bot-checked live, so
// the one-way leg searches of the round trip do not ask Google; their Google
// status says why.
func TestRoundTripSendsOneGooglePage(t *testing.T) {
	page, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_bcn_rt.html")
	if err != nil {
		t.Fatal(err)
	}
	var pages, other atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/travel/flights" {
			pages.Add(1)
			_, _ = w.Write(page)
			return
		}
		other.Add(1)
		http.NotFound(w, r)
	}))
	defer ts.Close()

	res, err := SearchFlightsWithClient(t.Context(), batchexec.NewTestClient(ts.URL), "AMS", "BCN", "2027-04-08", SearchOptions{ReturnDate: "2027-04-15", afklmNewProvider: noAFKLM})
	if n := pages.Load(); n != 1 {
		t.Fatalf("round trip sent %d Google page requests, want 1", n)
	}
	if err != nil || res == nil {
		t.Fatalf("round trip: %+v, err %v", res, err)
	}
	google := 0
	for _, f := range res.Flights {
		if f.Provider == "google_flights" {
			google++
		}
	}
	if google == 0 {
		t.Fatalf("no Google round-trip row in the result (%d rows)", len(res.Flights))
	}
	legs := 0
	for _, st := range res.ProviderStatuses {
		if st.ID == "outbound:google_flights" || st.ID == "inbound:google_flights" {
			legs++
			if !strings.Contains(st.Error, "one Google page") {
				t.Fatalf("leg status %+v: want it to say Google was not asked for the leg, and why", st)
			}
		}
	}
	if legs != 2 {
		t.Fatalf("%d Google leg statuses, want both legs to say Google was not asked", legs)
	}
}
