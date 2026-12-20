package flights

import (
	"encoding/json"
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

// echoQuery builds a ds:0 block in the captured pages' shape, one segment per
// {origin, destination, date}; an empty field is left out (unreadable).
func echoQuery(segs ...[3]string) any {
	var list []any
	for _, s := range segs {
		place := func(code string) any {
			if code == "" {
				return nil
			}
			return []any{[]any{[]any{code, 0.0}}}
		}
		var day any
		if s[2] != "" {
			day = s[2]
		}
		list = append(list, []any{place(s[0]), place(s[1]), nil, 0.0, nil, nil, day})
	}
	params := make([]any, 14)
	params[13] = list
	return []any{[]any{nil, nil, 0.0, "x"}, []any{2.0, params}}
}

// echoBlock is echoQuery as page markup, for pages served by a test server.
func echoBlock(t *testing.T, segs ...[3]string) string {
	t.Helper()
	raw, err := json.Marshal(echoQuery(segs...))
	if err != nil {
		t.Fatal(err)
	}
	return `<script>AF_initDataCallback({key: 'ds:0', hash: '1', data:` + string(raw) + `, sideChannel: {}});</script>`
}

// A metro code trvl's table does not know is not compared (stated limit); an
// airport of the same city as the one asked for passes; another city fails.
func TestRowCheckAllowsTheSameCity(t *testing.T) {
	rows := []models.FlightResult{{Legs: []models.FlightLeg{rowLeg("LGW", "BCN", "2027-04-08T07:10")}}}
	for _, origin := range []string{"LON", "LHR", "LGW"} {
		if err := rowsMatchRequest(rows, origin, "BCN", "2027-04-08", ""); err != nil {
			t.Errorf("origin %s with a Gatwick row: %v", origin, err)
		}
	}
	if err := rowsMatchRequest(rows, "CDG", "BCN", "2027-04-08", ""); err == nil {
		t.Error("a London row passed a Paris request")
	}
}

// A round trip must echo its return; an echo with another return date, or
// none, fails the native page. A connection through the destination does not
// count as arriving there.
func TestRoundTripEchoAndOutboundEnd(t *testing.T) {
	both := echoQuery([3]string{"AMS", "BCN", "2027-04-08"}, [3]string{"BCN", "AMS", "2027-04-15"})
	if err := queryEchoMatches(both, "AMS", "BCN", "2027-04-08", "2027-04-15"); err != nil {
		t.Fatalf("the matching round-trip echo failed: %v", err)
	}
	if err := queryEchoMatches(both, "AMS", "BCN", "2027-04-08", "2027-04-16"); err == nil {
		t.Error("an echo with another return date passed")
	}
	oneWay := echoQuery([3]string{"AMS", "BCN", "2027-04-08"})
	if err := queryEchoMatches(oneWay, "AMS", "BCN", "2027-04-08", "2027-04-15"); err == nil {
		t.Error("a one-way echo passed a round-trip request")
	}
	if err := queryEchoMatches(both, "AMS", "BCN", "2027-04-08", ""); err == nil {
		t.Error("a round-trip echo passed a one-way request")
	}
	// A partly unreadable echo still fails on the field it can read.
	noOrigin := echoQuery([3]string{"", "BCN", "2027-04-09"})
	if err := queryEchoMatches(noOrigin, "AMS", "BCN", "2027-04-08", ""); err == nil {
		t.Error("a readable wrong date passed because the origin was unreadable")
	}
	via := []models.FlightResult{{Legs: []models.FlightLeg{
		rowLeg("AMS", "BCN", "2027-04-08T07:00"), rowLeg("BCN", "MAD", "2027-04-08T11:00"),
	}}}
	if err := rowsMatchRequest(via, "AMS", "BCN", "2027-04-08", "2027-04-15"); err == nil {
		t.Error("an outbound ending in MAD passed a round trip to BCN")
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
