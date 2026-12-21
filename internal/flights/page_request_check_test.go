package flights

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
)

// MIK-11488: a results page is checked against the search it answers. Its
// ds:0 echo is the gate (readable, exact segment count, every field equal to
// what trvl sent); every row's first leg departs on the requested date. A
// mismatch fails the search; it is never shown as the answer.

func capturedPage(t *testing.T, name string) batchexec.FlightsPage {
	t.Helper()
	body, err := os.ReadFile("../batchexec/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return mustPage(t, body)
}

// Correct captured pages pass: one-way by airports, a city code (the echo
// holds Google's entity for London, the place table names it LON), and a
// native round trip.
func TestCapturedPagesAnswerTheirSearch(t *testing.T) {
	for _, tc := range []struct {
		file, from, to, date, ret string
	}{
		{"google_flights_page_ams_bcn.html", "AMS", "BCN", "2027-04-08", ""},
		{"google_flights_page_lon_bcn.html", "LON", "BCN", "2027-04-08", ""},
		{"google_flights_page_ams_bcn_rt.html", "AMS", "BCN", "2027-04-08", "2027-04-15"},
	} {
		res, err := DecodeGooglePage(capturedPage(t, tc.file), tc.from, tc.to, tc.date, SearchOptions{ReturnDate: tc.ret})
		if err != nil || !res.Success || res.Count == 0 {
			t.Errorf("%s: %+v, err %v; want its rows", tc.file, res, err)
		}
	}
}

// The same pages fail for any other search: another date, route or return,
// an airport inside the echoed city, or the other trip type.
func TestCapturedPagesFailForAnotherSearch(t *testing.T) {
	for _, tc := range []struct {
		file, from, to, date, ret string
	}{
		{"google_flights_page_ams_bcn.html", "AMS", "BCN", "2027-04-09", ""},
		{"google_flights_page_ams_bcn.html", "AMS", "MAD", "2027-04-08", ""},
		{"google_flights_page_ams_bcn.html", "AMS", "BCN", "2027-04-08", "2027-04-15"},
		{"google_flights_page_lon_bcn.html", "LHR", "BCN", "2027-04-08", ""},
		{"google_flights_page_ams_bcn_rt.html", "AMS", "BCN", "2027-04-08", "2027-04-16"},
		{"google_flights_page_ams_bcn_rt.html", "AMS", "BCN", "2027-04-08", ""},
	} {
		res, err := DecodeGooglePage(capturedPage(t, tc.file), tc.from, tc.to, tc.date, SearchOptions{ReturnDate: tc.ret})
		if err == nil || res.Success || !strings.Contains(err.Error(), "not for this search") {
			t.Errorf("%s for %s-%s %s/%s: %+v, err %v; want a mismatch failure", tc.file, tc.from, tc.to, tc.date, tc.ret, res, err)
		}
	}
}

// A page whose echo cannot be read fails as a layout change, empty or not.
func TestPageWithoutAReadableEchoFails(t *testing.T) {
	page := capturedPage(t, "google_flights_page_ams_bcn.html")
	page.Query = nil
	if _, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-08", SearchOptions{}); err == nil || !strings.Contains(err.Error(), "layout changed") {
		t.Fatalf("a page with no echo passed: %v", err)
	}
}

// The five cases of the round-trip review, each settled by the echo rule.
func TestEchoRuleSettlesTheReviewCases(t *testing.T) {
	out := [3]string{"AMS", "BCN", "2027-04-08"}
	back := [3]string{"BCN", "AMS", "2027-04-15"}
	for _, tc := range []struct {
		name    string
		query   any
		ret     string
		wantErr bool
	}{
		{"inbound after the return date", echoQuery(out, [3]string{"BCN", "AMS", "2027-04-16"}), "2027-04-15", true},
		{"unreadable return endpoints", echoQuery(out, [3]string{"", "", "2027-04-15"}), "2027-04-15", true},
		{"three segments", echoQuery(out, back, back), "2027-04-15", true},
		{"one malformed segment on a one-way", echoQuery(out, [3]string{"", "AMS", "2027-04-15"}), "", true},
		{"same-day round trip", echoQuery(out, [3]string{"BCN", "AMS", "2027-04-08"}), "2027-04-08", false},
		{"matching round trip", echoQuery(out, back), "2027-04-15", false},
		{"city entity missing from the place table", echoQuery([3]string{"/m/04jpl", "BCN", "2027-04-08"}), "", true},
	} {
		err := pageEchoMatches(tc.query, "AMS", "BCN", "2027-04-08", tc.ret)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err %v, want error %v", tc.name, err, tc.wantErr)
		}
	}
}

// A city echo stands only for a city code: BCN is an airport in the captured
// place table ([BCN, 0]), so a city-wide Barcelona echo (/m/01f62, whose
// record also says BCN) does not answer an airport search for BCN.
func TestCityEchoDoesNotAnswerAnAirportRequest(t *testing.T) {
	page := capturedPage(t, "google_flights_page_lon_bcn.html")
	seg := asList(listAt(listAt(listAt(asList(page.Query), 1), 1), 13)[0])
	seg[1] = []any{[]any{[]any{"/m/01f62", 4.0}}}
	if err := pageEchoMatches(page.Query, "LON", "BCN", "2027-04-08", ""); err == nil {
		t.Fatal("a city-wide Barcelona echo answered an airport search for BCN")
	}
}

// An echoed place has exactly one entry at each wrapper level; a second
// place group fails instead of being ignored.
func TestEchoedPlaceWithTwoGroupsFails(t *testing.T) {
	q := echoQuery([3]string{"AMS", "BCN", "2027-04-08"})
	seg := asList(listAt(listAt(asList(q), 1), 1)[13].([]any)[0])
	seg[0] = []any{[]any{[]any{"AMS", 0.0}}, []any{[]any{"RTM", 0.0}}}
	if err := pageEchoMatches(q, "AMS", "BCN", "2027-04-08", ""); err == nil {
		t.Fatal("an origin echoed as two places passed")
	}
}

// The kind comes from the request: BCN is an airport in trvl's own table, so
// a city echo cannot answer it even when the page's table leaves out
// [BCN, 0].
func TestCityEchoDoesNotAnswerAKnownAirportWithoutThePageEntry(t *testing.T) {
	page := capturedPage(t, "google_flights_page_lon_bcn.html")
	q := asList(page.Query)
	var kept []any
	for _, e := range asList(q[2]) {
		if key := asList(listAt(asList(e), 0)); len(key) == 2 && key[0] == "BCN" && key[1] == 0.0 {
			continue // the airport entry the review asked to remove
		}
		kept = append(kept, e)
	}
	q[2] = kept
	seg := asList(listAt(listAt(listAt(q, 1), 1), 13)[0])
	seg[1] = []any{[]any{[]any{"/m/01f62", 4.0}}}
	if err := pageEchoMatches(page.Query, "LON", "BCN", "2027-04-08", ""); err == nil {
		t.Fatal("a city-wide Barcelona echo answered an airport search for BCN with [BCN, 0] removed")
	}
}

// Guards: real searches still pass. The LON capture passes, LON being a code
// trvl's airport table does not know; the BER-BCN page built from the saved
// live answer passes too.
func TestRealSearchesStillPass(t *testing.T) {
	if knownAirport("LON") {
		t.Fatal("trvl's airport table now lists LON as an airport; the metro rule must be revisited")
	}
	if _, err := DecodeGooglePage(capturedPage(t, "google_flights_page_lon_bcn.html"), "LON", "BCN", "2027-04-08", SearchOptions{}); err != nil {
		t.Fatalf("the captured LON page failed: %v", err)
	}
	page, _ := livePage(t)
	res, err := DecodeGooglePage(mustPage(t, []byte(page)), "BER", "BCN", "2026-08-18", SearchOptions{})
	if err != nil || res.Count == 0 {
		t.Fatalf("the BER-BCN page failed: %+v, err %v", res, err)
	}
}

// Rows for another day fail even under a matching echo.
func TestRowsForAnotherDayFail(t *testing.T) {
	page := capturedPage(t, "google_flights_page_ams_bcn.html")
	page.Query = echoQuery([3]string{"AMS", "BCN", "2027-04-09"})
	if _, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-09", SearchOptions{}); err == nil || !strings.Contains(err.Error(), "departing 2027-04-08") {
		t.Fatalf("04-08 rows passed a 04-09 search: %v", err)
	}
}

// The only error ExtractFlightData can return for a block that passed the
// shape check is "no rows" (batchexec/decode.go:179): a well-formed block with
// empty buckets and a matching echo is an empty answer.
func TestWellFormedBlockIsEmptyOnlyWithoutRows(t *testing.T) {
	for _, data := range []any{
		[]any{nil, nil, nil, nil},
		[]any{nil, nil, []any{}, []any{}},
		[]any{nil, nil, []any{[]any{}}, []any{nil}},
	} {
		page := batchexec.FlightsPage{Shape: batchexec.PageResults, Status: http.StatusOK, Data: data,
			Query: echoQuery([3]string{"AMS", "BCN", "2027-04-08"})}
		res, err := DecodeGooglePage(page, "AMS", "BCN", "2027-04-08", SearchOptions{})
		if err != nil || !res.Success || res.Count != 0 {
			t.Fatalf("%v: %+v, err %v; want a successful empty answer", data, res, err)
		}
	}
}

// echoQuery builds a ds:0 block in the captured pages' shape, one segment per
// {origin, destination, date}; a code starting with "/m/" is echoed as a city
// entity (kind 4), anything else as an airport (kind 0); an empty field is
// left out (unreadable). The place table is empty.
func echoQuery(segs ...[3]string) any {
	place := func(code string) any {
		if code == "" {
			return nil
		}
		kind := 0.0
		if strings.HasPrefix(code, "/m/") {
			kind = 4
		}
		return []any{[]any{[]any{code, kind}}}
	}
	var list []any
	for _, s := range segs {
		var day any
		if s[2] != "" {
			day = s[2]
		}
		list = append(list, []any{place(s[0]), place(s[1]), nil, 0.0, nil, nil, day})
	}
	params := make([]any, 14)
	params[13] = list
	return []any{[]any{nil, nil, 0.0, "x"}, []any{2.0, params}, []any{}}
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
