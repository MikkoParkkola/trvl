package optimizer

import (
	"slices"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func hiddenCityCandidates(in OptimizeInput) []*candidate {
	var out []*candidate
	for _, c := range expandCandidates(in) {
		if slices.Contains(c.hackTypes, "hidden_city") {
			out = append(out, c)
		}
	}
	return out
}

// Old behaviour caught: hidden-city candidates were added for return trips and
// for travellers with a checked bag.
func TestTrueSavings_HiddenCityCandidatesOnlyWhenUsable(t *testing.T) {
	in := OptimizeInput{Origin: "HEL", Destination: "AMS", DepartDate: "2027-05-07"}
	if len(hiddenCityCandidates(in)) == 0 {
		t.Fatal("one-way without bags: want hidden-city candidates")
	}
	bag, ret := in, in
	bag.NeedCheckedBag = true
	ret.ReturnDate = "2027-05-14"
	if got := hiddenCityCandidates(bag); len(got) != 0 {
		t.Errorf("checked bag: %d hidden-city candidates", len(got))
	}
	if got := hiddenCityCandidates(ret); len(got) != 0 {
		t.Errorf("return trip: %d hidden-city candidates", len(got))
	}
}

// Old behaviour caught: the cheapest flight to the city beyond was priced even
// when it never stops at the destination.
func TestTrueSavings_HiddenCityPricesOnlyPassingFlights(t *testing.T) {
	in := OptimizeInput{Origin: "HEL", Destination: "AMS", DepartDate: "2027-05-07", CarryOnOnly: true}
	leg := func(from, to string) models.FlightLeg {
		return models.FlightLeg{DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to}}
	}
	direct := models.FlightResult{Price: 60, Currency: "EUR", Legs: []models.FlightLeg{leg("HEL", "ARN")}}
	via := models.FlightResult{Price: 90, Currency: "EUR", Legs: []models.FlightLeg{leg("HEL", "AMS"), leg("AMS", "ARN")}}
	noLegs := models.FlightResult{Price: 50, Currency: "EUR"}
	for _, c := range []struct {
		name    string
		flights []models.FlightResult
		want    float64
	}{
		{"none passes", []models.FlightResult{direct, noLegs}, 0},
		{"the passing one's price", []models.FlightResult{direct, via, noLegs}, 90},
	} {
		cand := hiddenCityCandidates(in)[0]
		cand.searched, cand.flights = true, c.flights
		priceCandidate(t.Context(), cand, in)
		if cand.baseCost != c.want {
			t.Errorf("%s: base cost %v, want %v", c.name, cand.baseCost, c.want)
		}
	}
}
