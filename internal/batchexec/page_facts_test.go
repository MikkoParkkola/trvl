package batchexec

import (
	"strings"
	"testing"
)

// The facts name each block, its properties and the kind of its data. Route
// text inside a block must stay out of them.
func TestPageFacts(t *testing.T) {
	body := strings.Join([]string{
		`<head><title>Oslo to Rome | Google Flights</title></head>`,
		`<script>AF_initDataCallback({key: 'ds:0', hash: '1', data:[["OSLO-ROME"]], sideChannel: {}});</script>`,
		`<script>AF_initDataCallback({key: 'ds:1', isError:  true , hash: '2', data:null, sideChannel: {}});</script>`,
	}, "\n")
	want := `0 KB; ds:0 (hash: '1') list; ds:1 (isError: true , hash: '2') null`
	if got := pageFacts([]byte(body)); got != want {
		t.Errorf("facts = %s\nwant    %s", got, want)
	}
	if got := pageFacts([]byte(strings.Repeat(" ", 2048))); got != "2 KB; no data blocks" {
		t.Errorf("facts of a blank page = %s", got)
	}
}

// The front page and its shell are told apart from a results page and from a
// layout change.
func TestFrontPageIsNotResultsAndNotALayoutChange(t *testing.T) {
	block := func(data string) string {
		return "<script>AF_initDataCallback({key: 'ds:1', hash: '5', data:" + data + ", sideChannel: {}});</script>"
	}
	const front = "<title>Find Cheap Flights Worldwide &amp; Book Your Ticket - Google</title>"
	for name, tc := range map[string]struct {
		body string
		want FlightsPageShape
	}{
		"front page":             {front + block("[[null,null,0],[[8]]]"), PageFront},
		"empty shell":            {"<title>Google Flights</title>", PageFront},
		"results":                {"<title>Oslo to Rome | Google Flights</title>" + block("[null,null,[],null]"), PageResults},
		"short data, own title":  {"<title>Oslo to Rome | Google Flights</title>" + block("[null,null]"), PageResults},
		"no data, unknown title": {"<title>Something new</title>", PageNoData},
		"refusal, front title":   {front + block(`[null,["travel.frontend.flights.ErrorResponse"]]`), PageErrorResponse},
	} {
		if got := classifyFlightsPage(200, "", []byte(tc.body)).Shape; got != tc.want {
			t.Errorf("%s: shape %v, want %v", name, got, tc.want)
		}
	}
}
