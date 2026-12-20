package flights

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488 second-vendor review: a results page is checked against the
// request it answers. A page for another day or route fails the search, with
// what differed named; it is never shown as the answer.

func realPage(t *testing.T) batchexec.FlightsPage {
	t.Helper()
	body, err := os.ReadFile("../batchexec/testdata/google_flights_page_ams_bcn.html")
	if err != nil {
		t.Fatal(err)
	}
	return mustPage(t, body)
}

func TestPageForAnotherDateFails(t *testing.T) {
	page := realPage(t)
	page.Query = nil // the rows alone must catch it
	res, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-09", SearchOptions{})
	if err == nil || res.Success || !strings.Contains(err.Error(), "2027-04-08") {
		t.Fatalf("rows for 04-08 answered a 04-09 search: %+v, err %v", res, err)
	}
}

func TestPageForAnotherRouteFails(t *testing.T) {
	page := realPage(t)
	page.Query = nil
	res, err := DecodeGooglePage(page, "AMS", "MAD", "2027-04-08", SearchOptions{})
	if err == nil || res.Success || !strings.Contains(err.Error(), "BCN") {
		t.Fatalf("AMS-BCN rows answered an AMS-MAD search: %+v, err %v", res, err)
	}
}

// The page echoes the search it answered (ds:0); an echo for another search
// fails even before the rows are read.
func TestPageEchoForAnotherSearchFails(t *testing.T) {
	page := realPage(t)
	if page.Query == nil {
		t.Fatal("the captured page carries no ds:0 echo; the test proves nothing")
	}
	if _, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-08", SearchOptions{}); err != nil {
		t.Fatalf("the matching echo failed: %v", err)
	}
	if _, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-10", SearchOptions{}); err == nil || !strings.Contains(err.Error(), "asked") {
		t.Fatalf("an echo for another date passed: %v", err)
	}
}

func rowLeg(from, to, dep string) models.FlightLeg {
	return models.FlightLeg{DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to}, DepartureTime: dep}
}

// A metro code trvl's table does not know is not compared (stated limit); an
// airport of the same city as the one asked for passes; another city fails.
func TestRowCheckAllowsTheSameCity(t *testing.T) {
	rows := []models.FlightResult{{Legs: []models.FlightLeg{rowLeg("LGW", "BCN", "2027-04-08T07:10")}}}
	for _, origin := range []string{"LON", "LHR", "LGW"} {
		if err := rowsMatchRequest(rows, origin, "BCN", "2027-04-08", false); err != nil {
			t.Errorf("origin %s with a Gatwick row: %v", origin, err)
		}
	}
	if err := rowsMatchRequest(rows, "CDG", "BCN", "2027-04-08", false); err == nil {
		t.Error("a London row passed a Paris request")
	}
}

// The only error ExtractFlightData can return for a block that passed the
// shape check is "no rows" (batchexec/decode.go:179): a well-formed block with
// empty buckets is an empty answer, and one with rows is never read as empty.
func TestWellFormedBlockIsEmptyOnlyWithoutRows(t *testing.T) {
	for _, data := range []any{
		[]any{nil, nil, nil, nil},
		[]any{nil, nil, []any{}, []any{}},
		[]any{nil, nil, []any{[]any{}}, []any{nil}},
	} {
		page := batchexec.FlightsPage{Shape: batchexec.PageResults, Status: http.StatusOK, Data: data}
		res, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-08", SearchOptions{})
		if err != nil || !res.Success || res.Count != 0 {
			t.Fatalf("%v: %+v, err %v; want a successful empty answer", data, res, err)
		}
	}
}
