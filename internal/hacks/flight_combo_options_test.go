package hacks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// comboSearch answers with the fare for two adults in business and with a far
// lower one for any other party or cabin, and records what each search asked.
func comboSearch(fares map[string]float64, asked *[]flights.SearchOptions) flights.SearchFunc {
	var mu sync.Mutex
	return func(_ context.Context, from, to, date string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		*asked = append(*asked, o)
		mu.Unlock()
		price := fares[from+">"+to+"|"+date+"|"+o.ReturnDate]
		if o.Adults != 2 || o.CabinClass != models.Business {
			price /= 10
		}
		return &models.FlightSearchResult{Success: price > 0, Flights: []models.FlightResult{{Price: price, Currency: "EUR"}}}, nil
	}
}

func TestFlightCombo_SearchesCarryTheUsersOptions(t *testing.T) {
	const out2, ret2 = "2027-06-04", "2027-06-11"
	user := flights.SearchOptions{Adults: 2, CabinClass: models.Business, CheckedBags: 1, Airlines: []string{"AY"}}
	for _, c := range []struct {
		name           string
		trips          []TripLeg
		fares          map[string]float64
		searches       int
		price, savings float64
	}{
		{"split", []TripLeg{{tsOut, tsRet}}, map[string]float64{
			"HEL>CDG|" + tsOut + "|" + tsRet: 1200,
			"HEL>CDG|" + tsOut + "|":         500,
			"CDG>HEL|" + tsRet + "|":         450.5,
		}, 3, 950.5, 249.5},
		{"nested", []TripLeg{{tsOut, tsRet}, {out2, ret2}}, map[string]float64{
			"HEL>CDG|" + tsOut + "|" + tsRet: 1200,
			"HEL>CDG|" + out2 + "|" + ret2:   1000,
			"HEL>CDG|" + tsOut + "|" + ret2:  900,
			"HEL>CDG|" + out2 + "|" + tsRet:  800.25,
		}, 4, 1700.25, 499.75},
	} {
		t.Run(c.name, func(t *testing.T) {
			var asked []flights.SearchOptions
			hs := DetectFlightCombo(context.Background(), FlightComboInput{Origin: "HEL", Destination: "CDG", Trips: c.trips,
				Currency: "EUR", Search: user, SearchOverride: comboSearch(c.fares, &asked)})
			if len(hs) != 1 || hs[0].Price != c.price || hs[0].Savings != c.savings {
				t.Errorf("got %+v, want one offer at %v saving %v for the whole party", hs, c.price, c.savings)
			}
			if len(asked) != c.searches {
				t.Errorf("%d searches, want %d", len(asked), c.searches)
			}
			for _, o := range asked {
				if o.Adults != 2 || o.CabinClass != models.Business || o.CheckedBags != 1 || len(o.Airlines) != 1 || o.Currency != "EUR" {
					t.Errorf("search asked for %d adults, cabin %v, %d bags, airlines %v, %q", o.Adults, o.CabinClass, o.CheckedBags, o.Airlines, o.Currency)
				}
			}
		})
	}
}

// The other flight sources answer only to the shared client, which
// flights.SearchFlights always uses. A detector that passes a client of its own
// could ask Google alone. rail_fly.go passes the shared one to its test seam.
func TestDetectorsSearchThroughTheSharedClient(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no source files: %v", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "rail_fly.go" {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "flights.SearchFlightsWithClient(") {
			t.Errorf("%s passes its own client; use DetectorInput.searchFlights", f)
		}
	}
}
