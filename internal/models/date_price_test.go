package models

import (
	"encoding/json"
	"testing"
)

// The airline of a day's fare is for the bag fee only; `trvl dates` prints the
// same fields as before.
func TestDatePriceResult_AirlineIsNotPrinted(t *testing.T) {
	got, err := json.Marshal(DatePriceResult{Date: "2027-03-01", Price: 60, Currency: "EUR", Airline: "Ryanair", AirlineCode: "FR"})
	if want := `{"date":"2027-03-01","price":60,"currency":"EUR"}`; err != nil || string(got) != want {
		t.Errorf("got %s, %v; want %s", got, err, want)
	}
}
