package models

import (
	"encoding/json"
	"testing"
)

// MIK-11544 PR 1: a date row's JSON carries fare_type and warning under the
// names the MCP output schema declares, and a one-way row carries neither.
func TestDatePriceResultFareTypeJSON(t *testing.T) {
	cases := []struct {
		row  DatePriceResult
		want string
	}{
		{
			DatePriceResult{Date: "2027-03-01", Price: 90, Currency: "EUR", ReturnDate: "2027-03-06", FareType: FareRoundTrip, Warning: "w"},
			`{"date":"2027-03-01","price":90,"currency":"EUR","return_date":"2027-03-06","fare_type":"round_trip","warning":"w"}`,
		},
		{
			DatePriceResult{Date: "2027-03-01", Price: 100, Currency: "EUR", ReturnDate: "2027-03-06", FareType: FareSplitTickets},
			`{"date":"2027-03-01","price":100,"currency":"EUR","return_date":"2027-03-06","fare_type":"split_tickets"}`,
		},
		{ // MIK-11971: a calendar price that was not searched again
			DatePriceResult{Date: "2027-03-01", Price: 80, Currency: "EUR", ReturnDate: "2027-03-06", Approximate: true},
			`{"date":"2027-03-01","price":80,"currency":"EUR","return_date":"2027-03-06","approximate":true}`,
		},
		{
			DatePriceResult{Date: "2027-03-01", Price: 60, Currency: "EUR"},
			`{"date":"2027-03-01","price":60,"currency":"EUR"}`,
		},
	}
	for _, tc := range cases {
		got, err := json.Marshal(tc.row)
		if err != nil || string(got) != tc.want {
			t.Fatalf("json %s (%v), want %s", got, err, tc.want)
		}
	}
}
