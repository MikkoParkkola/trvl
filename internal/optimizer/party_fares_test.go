package optimizer

import (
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
		priceCandidate(c, OptimizeInput{Guests: guests, CarryOnOnly: true})
		if c.allInCost != want || c.transferCost != want-200 {
			t.Errorf("%d guests: transfer %v, all-in %v; want %v, %v", guests, c.transferCost, c.allInCost, want-200, want)
		}
	}
	for guests, want := range map[int]float64{0: 40, 1: 40, 2: 80} {
		c := &candidate{prePriced: true, baseCost: 40}
		priceCandidate(c, OptimizeInput{Guests: guests})
		if c.allInCost != want || c.baseCost != want {
			t.Errorf("rail for %d guests: base %v, all-in %v; want %v", guests, c.baseCost, c.allInCost, want)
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
		priceCandidate(c, in)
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
