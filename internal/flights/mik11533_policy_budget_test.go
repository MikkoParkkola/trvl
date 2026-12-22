package flights

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// The saved flight budget is in the user's display currency. Fares in another
// currency (an explicit --currency) are compared with it only after it is
// converted; with no rate, no number of another currency filters them.
func TestMIK11533_SavedBudgetIsConvertedToTheFaresCurrency(t *testing.T) {
	saved := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = saved })
	flightCurrencyConverter = func(_ context.Context, amount float64, from, to string) (float64, string) {
		if from == "EUR" && to == "USD" {
			return amount * 2, to // 1 EUR = 2 USD
		}
		return amount, from
	}
	prefs := &preferences.Preferences{BudgetFlightMax: 100, DisplayCurrency: "EUR"}
	fares := func(currency string) *models.FlightSearchResult {
		return &models.FlightSearchResult{Success: true, Count: 2, Flights: []models.FlightResult{
			{Price: 150, Currency: currency}, {Price: 250, Currency: currency},
		}}
	}

	usd := fares("USD") // the 100 EUR budget is 200 USD
	ApplySharedFlightPolicy(usd, prefs, false)
	if len(usd.Flights) != 1 || usd.Flights[0].Price != 150 {
		t.Errorf("USD fares under a 100 EUR budget = %+v, want only the 150 USD one", usd.Flights)
	}

	eur := fares("EUR")
	ApplySharedFlightPolicy(eur, prefs, false)
	if len(eur.Flights) != 0 {
		t.Errorf("EUR fares under a 100 EUR budget = %+v, want none", eur.Flights)
	}

	noRate := fares("GBP") // no rate from EUR to GBP
	ApplySharedFlightPolicy(noRate, prefs, false)
	if len(noRate.Flights) != 2 {
		t.Errorf("GBP fares with no rate = %+v, want both kept: 100 EUR cannot judge them", noRate.Flights)
	}
}
