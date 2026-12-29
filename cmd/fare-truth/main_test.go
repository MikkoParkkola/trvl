package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/faretruth"
)

const record = `searchDate,flightDate,startingAirport,destinationAirport,totalFare,segmentsDepartureTimeEpochSeconds,segmentsArrivalTimeEpochSeconds,segmentsAirlineCode
2022-04-20,2022-05-01,BOS,ATL,120.50,1651400000,1651410000,DL
2022-04-20,2022-05-01,ATL,BOS,90.00,1651400000,1651410000,DL
`

func TestRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"slice", dir}, strings.NewReader(record), &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "1 search days\n" {
		t.Errorf("slice said %q", got)
	}
	out.Reset()
	if err := run([]string{"ask", dir, "3", "1"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	var questions []faretruth.Question
	if err := json.Unmarshal(out.Bytes(), &questions); err != nil || len(questions) != 1 || questions[0].Depart != "2022-05-01" {
		t.Errorf("ask gave %s (%v)", out.String(), err)
	}
	out.Reset()
	if err := run([]string{"cheapest", dir}, nil, &out); err != nil || out.String() != "2022-04-20,ATL,BOS,2022-05-01,9000\n2022-04-20,BOS,ATL,2022-05-01,12050\n" {
		t.Errorf("cheapest gave %s (%v)", out.String(), err)
	}
	for _, bad := range [][]string{nil, {"slice"}, {"cheapest", t.TempDir()}, {"replay", "x"}, {"replay", "1"}, {"ask", dir, "x", "1"}, {"ask", dir, "3", "900"}} {
		if err := run(bad, strings.NewReader(""), &out); err == nil {
			t.Errorf("run(%q) must fail", bad)
		}
	}
}
