package models

import (
	"encoding/json"
	"testing"
)

// The notes and counts a flight search carries about fares it listed apart or
// limits it could not apply reach the public JSON under these names, and a
// search with none of them adds no keys.
func TestFlightSearchResultNoteFieldsJSON(t *testing.T) {
	full, err := json.Marshal(FlightSearchResult{
		Success:         true,
		UnrankedOmitted: 3,
		BudgetNote:      "1 fare above the 105 EUR limit; the cheapest is 108 EUR",
		CurrencyNote:    "no exchange rate from USD to EUR: fares listed apart, not ranked",
		LoungeNote:      "Lounges could not be checked at DOH.",
	})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(full, &got); err != nil {
		t.Fatal(err)
	}
	if got["unranked_omitted"] != float64(3) || got["budget_note"] == nil || got["currency_note"] == nil || got["lounge_note"] == nil {
		t.Errorf("fields = %v, want unranked_omitted, budget_note, currency_note and lounge_note", got)
	}

	empty, err := json.Marshal(FlightSearchResult{Success: true})
	if err != nil {
		t.Fatal(err)
	}
	var none map[string]any
	if err := json.Unmarshal(empty, &none); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"unranked_omitted", "budget_note", "currency_note", "lounge_note", "unranked_fares"} {
		if _, ok := none[key]; ok {
			t.Errorf("a search with nothing apart carries %q", key)
		}
	}
}

// Carriers serve the airline filter only; they add no key to a leg's JSON.
func TestFlightLegCarriersStayOutOfTheJSON(t *testing.T) {
	plain, err := json.Marshal(FlightLeg{Airline: "Finnair, Ryanair"})
	if err != nil {
		t.Fatal(err)
	}
	with, err := json.Marshal(FlightLeg{Airline: "Finnair, Ryanair", Carriers: "AY FR"})
	if err != nil || string(with) != string(plain) {
		t.Errorf("leg JSON = %s, want %s (%v)", with, plain, err)
	}
}
