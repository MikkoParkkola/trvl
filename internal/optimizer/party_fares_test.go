package optimizer

import (
	"slices"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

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
