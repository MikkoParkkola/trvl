package hacks

import (
	"context"
	"sync/atomic"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// currencyConverter is the currency-conversion seam every detector must go
// through instead of calling destinations.ConvertCurrency directly.
type currencyConverter func(ctx context.Context, amount float64, from, to string) (float64, string)

// convertCurrencySeam holds the active converter. Production wires it to
// destinations.ConvertCurrency; tests swap in a deterministic fake.
//
// It is atomic rather than a plain var because detector goroutines can outlive
// the call that started them. DetectAll returns at its caller's deadline and
// leaves stragglers finishing, so a detector from one test can still be reading
// this while the next test writes it — a real data race that CI caught with
// -race and a plain var could not prevent. Sequencing test writes cannot fix it;
// the reader is not under the test's control.
var convertCurrencySeam atomic.Pointer[currencyConverter]

func init() {
	setCurrencyConverter(destinations.ConvertCurrency)
}

// setCurrencyConverter installs a converter. Tests use swapCurrencyConverter.
func setCurrencyConverter(fn currencyConverter) {
	convertCurrencySeam.Store(&fn)
}

// currentCurrencyConverter returns the active converter.
func currentCurrencyConverter() currencyConverter {
	return *convertCurrencySeam.Load()
}

// convertCurrency converts amount from `from` into `target` through the
// package's currency seam and reports whether the conversion actually landed
// in target. This is the single gate every hack detector must pass a price
// through before combining it with, or displaying it alongside, a price
// already expressed in a different currency: a non-ok result means the
// caller must drop the candidate rather than mix denominations or mislabel a
// total. amount<=0 is always non-convertible (nothing to display), and so is an
// amount without a currency: nobody knows what it is worth.
func convertCurrency(ctx context.Context, amount float64, from, target string) (float64, bool) {
	if amount <= 0 || from == "" {
		return 0, false
	}
	conv, gotCur := currentCurrencyConverter()(ctx, amount, from, target)
	if gotCur != target {
		return 0, false
	}
	return conv, true
}

// cheapestFlightPriceInTarget returns the cheapest positive flight price
// after converting every flight's price into target via convertCurrency,
// together with an ok flag. Flights that are non-positive or inconvertible
// into target are skipped rather than shown unconverted or mislabelled.
// Returns (0, false) when nothing is convertible.
//
// Every detector converts through here, so tests can inject the rates.
func cheapestFlightPriceInTarget(ctx context.Context, r *models.FlightSearchResult, target string) (float64, bool) {
	if r == nil || !r.Success {
		return 0, false
	}
	best := 0.0
	found := false
	for _, f := range r.Flights {
		conv, ok := convertCurrency(ctx, f.Price, f.Currency, target)
		if !ok {
			continue
		}
		if !found || conv < best {
			best, found = conv, true
		}
	}
	return best, found
}
