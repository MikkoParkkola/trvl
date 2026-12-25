package flights

import (
	"os"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// TestParseFlights_UnpricedResultsAreLabelled (MIK-11051): Google lists some
// itineraries with an empty price array. This fixture is a real AMS->CPH reply
// captured 2026-12-06 in which 49 of 140 entries, mostly KL+SK combinations,
// carry no price. Those must say their price is unavailable instead of reading
// as a free flight; priced ones must not.
func TestParseFlights_UnpricedResultsAreLabelled(t *testing.T) {
	body, err := os.ReadFile("testdata/google_flights_live_unpriced_sk.json")
	if err != nil {
		t.Fatal(err)
	}
	inner, err := batchexec.DecodeFlightResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := batchexec.ExtractFlightData(inner)
	if err != nil {
		t.Fatal(err)
	}
	flights := parseFlights(raw)

	unpriced := 0
	for i, f := range flights {
		switch {
		case f.Price <= 0:
			unpriced++
			if f.PriceProvenance != models.PriceUnavailable {
				t.Errorf("flight %d: price %v, provenance %q, want %q", i, f.Price, f.PriceProvenance, models.PriceUnavailable)
			}
		case f.PriceProvenance == models.PriceUnavailable:
			t.Errorf("flight %d: priced %v but labelled unavailable", i, f.Price)
		}
	}
	if len(flights) != 140 || unpriced != 49 {
		t.Fatalf("fixture parsed to %d flights, %d unpriced; want 140 and 49", len(flights), unpriced)
	}
}

// TestLabelUnpricedFlights covers results from any provider in the merged path,
// through the annotation step every merged search runs.
func TestLabelUnpricedFlights(t *testing.T) {
	fl := []models.FlightResult{{Price: 0}, {Price: 120, Currency: "EUR"}, {Price: -1}, {Price: 99, PriceProvenance: models.PriceUnavailable}}
	annotateFlightConfidence(fl, time.Now(), time.Time{})
	if fl[0].PriceProvenance != models.PriceUnavailable || fl[2].PriceProvenance != models.PriceUnavailable {
		t.Errorf("unpriced not labelled: %q %q", fl[0].PriceProvenance, fl[2].PriceProvenance)
	}
	if fl[1].PriceProvenance != "" || fl[3].PriceProvenance != "" {
		t.Errorf("priced flight labelled %q / %q (a merge priced the second)", fl[1].PriceProvenance, fl[3].PriceProvenance)
	}
}
