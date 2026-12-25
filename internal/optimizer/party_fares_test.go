package optimizer

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Ground fares in the hacks tables are one traveller's ticket.
func TestPriceCandidate_CountsGroundFaresForEveryTraveller(t *testing.T) {
	for guests, want := range map[int]float64{0: 230, 1: 230, 2: 260} {
		c := &candidate{origin: "TLL", dest: "BCN", transferCost: 30, flights: []models.FlightResult{{
			Price: 200, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: "AY"}},
		}}}
		priceCandidate(t.Context(), c, OptimizeInput{Guests: guests, CarryOnOnly: true})
		if c.allInCost != want || c.transferCost != want-200 {
			t.Errorf("%d guests: transfer %v, all-in %v; want %v, %v", guests, c.transferCost, c.allInCost, want-200, want)
		}
	}
	for guests, want := range map[int]float64{0: 40, 1: 40, 2: 80} {
		c := &candidate{prePriced: true, baseCost: 40, currency: "EUR"}
		priceCandidate(t.Context(), c, OptimizeInput{Guests: guests})
		if c.allInCost != want || c.baseCost != want {
			t.Errorf("rail for %d guests: base %v, all-in %v; want %v", guests, c.baseCost, c.allInCost, want)
		}
	}
}

// The hacks tables are in euros: a cost is converted into the currency the
// candidate is ranked in, and without a rate the candidate is not offered.
func TestPriceCandidate_ConvertsEuroGroundCosts(t *testing.T) {
	saved := convertCurrency
	t.Cleanup(func() { convertCurrency = saved })
	convertCurrency = func(_ context.Context, amount float64, from, to string) (float64, string) {
		if from == "EUR" && to == "SEK" {
			return amount * 11, to
		}
		return amount, from
	}
	rail := func(currency string) *candidate {
		return &candidate{searched: true, prePriced: true, baseCost: 40, currency: currency, hackTypes: []string{"rail_competition"}}
	}
	fly := func(currency string, transfer float64) *candidate {
		return &candidate{searched: true, transferCost: transfer, hackTypes: []string{"positioning"},
			flights: []models.FlightResult{{Price: 2000, Currency: currency}}}
	}
	for _, c := range []struct {
		name                     string
		cand                     *candidate
		base, transfer, allInOut float64
		currency                 string
	}{
		{"rail, known rate", rail("SEK"), 880, 0, 880, "SEK"},
		{"rail, currency in lower case", rail("sek"), 880, 0, 880, "SEK"},
		{"transfer, known rate", fly("SEK", 30), 2000, 660, 2660, "SEK"},
		{"transfer to a euro fare", fly("EUR", 30), 2000, 60, 2060, "EUR"},
		{"no transfer needs no rate", fly("XYZ", 0), 2000, 0, 2000, "XYZ"},
	} {
		priceCandidate(t.Context(), c.cand, OptimizeInput{Guests: 2, Currency: "SEK", CarryOnOnly: true})
		if got := c.cand; got.baseCost != c.base || got.transferCost != c.transfer || got.allInCost != c.allInOut || got.currency != c.currency {
			t.Errorf("%s: base %v, transfer %v, all-in %v %s; want %v, %v, %v %s", c.name,
				got.baseCost, got.transferCost, got.allInCost, got.currency, c.base, c.transfer, c.allInOut, c.currency)
		}
	}
	for name, c := range map[string]*candidate{"rail": rail("XYZ"), "transfer": fly("XYZ", 30), "fare without a currency": fly("", 30)} {
		in := OptimizeInput{Guests: 2, Currency: "XYZ", CarryOnOnly: true, MaxResults: 5}
		priceCandidate(t.Context(), c, in)
		if got := rankCandidates([]*candidate{c}, in); len(got.Options) != 0 {
			t.Errorf("%s with no known rate is still offered: %+v", name, got.Options)
		}
	}
}

func TestExpandCandidates_GroundFaresForGroups(t *testing.T) {
	strategies := func(origin, dest string, guests int) string {
		var all []string
		for _, c := range expandCandidates(OptimizeInput{Origin: origin, Destination: dest, DepartDate: "2027-03-10", Guests: guests}) {
			all = append(all, c.strategy)
		}
		return strings.Join(all, "\n")
	}
	if got := strategies("MAD", "BCN", 2); !strings.Contains(got, "fares from €7 per person") {
		t.Errorf("rail fare does not say per person:\n%s", got)
	}
	// The ferry table does not say whether its price is per person or per cabin.
	for guests, want := range map[int]bool{0: true, 1: true, 2: false} {
		if got := strategies("HEL", "ARN", guests); strings.Contains(got, "Overnight ferry") != want {
			t.Errorf("%d guests: ferry offered want %v:\n%s", guests, want, got)
		}
	}
}

// MIK-11941: a fare is the party's total; bag fees and the error-fare limits
// are for one traveller. HEL to BCN one way: 30 or less each is an error fare.
func TestPriceCandidate_CountsEveryTraveller(t *testing.T) {
	price := func(fare float64, guests int, in OptimizeInput, airline string) *candidate {
		in.Guests = guests
		c := &candidate{origin: "HEL", dest: "BCN", searched: true, flights: []models.FlightResult{{
			Price: fare, Currency: "EUR", Legs: []models.FlightLeg{{AirlineCode: airline}},
		}}}
		priceCandidate(t.Context(), c, in)
		return c
	}
	for guests, bags := range map[int]float64{0: 15, 1: 15, 2: 30} {
		if c := price(400, guests, OptimizeInput{}, "FR"); c.baseCost != 400 || c.bagCost != bags || c.allInCost != 400+bags {
			t.Errorf("%d guests: base %v, bags %v, all-in %v; want 400, %v, %v", guests, c.baseCost, c.bagCost, c.allInCost, bags, 400+bags)
		}
	}

	for fare, want := range map[float64]bool{60: true, 600: false} {
		if c := price(fare, 3, OptimizeInput{}, "AY"); slices.Contains(c.hackTypes, "error_fare") != want {
			t.Errorf("%v for three: hack types %v, error fare want %v", fare, c.hackTypes, want)
		}
	}
}
