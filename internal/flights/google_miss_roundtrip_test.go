package flights

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488: the retry note and link belong on the search the user asked for,
// once. A round trip's one-way legs never ask Google by design, so they carry
// no note; the native round-trip row does when Google gave no fares.

func roundTripRetryLinks(res *models.FlightSearchResult) []models.ProviderStatus {
	var out []models.ProviderStatus
	for _, st := range res.ProviderStatuses {
		if st.FixHintCode == models.FixHintGoogleRetryLink {
			out = append(out, st)
		}
	}
	return out
}

func TestServedRoundTripPrintsNoGoogleRetryNote(t *testing.T) {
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
	res, err := SearchFlightsWithClient(WithGoogleGrant(t.Context()), batchexec.NewTestClient(ts.URL), "AMS", "BCN", "2027-04-08", SearchOptions{ReturnDate: "2027-04-15", afklmNewProvider: noAFKLM})
	if err != nil || res == nil {
		t.Fatalf("round trip: %+v, err %v", res, err)
	}
	if links := roundTripRetryLinks(res); len(links) != 0 {
		t.Fatalf("a served round trip carries retry notes: %+v", links)
	}
	if notes := models.ProviderNoteLines(res.ProviderStatuses); strings.Contains(notes, "open this search in your browser") {
		t.Fatalf("a served round trip prints a Google note:\n%s", notes)
	}
}

func TestRefusedRoundTripHasOneNoteWithTheRoundTripLink(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/travel/flights" {
			w.Header().Set("Location", "/sgsync?continue=x")
			w.WriteHeader(http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()
	client := batchexec.NewTestClient(ts.URL)
	res, _ := SearchFlightsWithClient(WithGoogleGrant(t.Context()), client, "AMS", "BCN", "2027-04-08", SearchOptions{ReturnDate: "2027-04-15", afklmNewProvider: noAFKLM})
	if res == nil {
		t.Fatal("no result")
	}
	links := roundTripRetryLinks(res)
	if len(links) != 1 || links[0].ID != "native_roundtrip:google_flights" {
		t.Fatalf("retry notes %+v; want exactly one, on the native round-trip row", links)
	}
	want := GooglePageURL("AMS", "BCN", "2027-04-08", SearchOptions{ReturnDate: "2027-04-15"})
	if !strings.Contains(links[0].FixHint, want) || links[0].RetryAfter == "" {
		t.Fatalf("note %+v; want the round-trip page %q and a retry time", links[0], want)
	}
}
