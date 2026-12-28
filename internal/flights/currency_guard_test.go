package flights

import (
	"context"
	"fmt"
	"os"
	"runtime/debug"

	"github.com/MikkoParkkola/trvl/internal/netguard"
)

// A test must never fetch live exchange rates. flightCurrencyConverter's
// default, destinations.ConvertCurrency, downloads rates on first use; a
// round-trip test did so on 2026-12-21 (MIK-11488). For every test in this
// package the default is replaced by one that ends the test run on a conversion
// between two currencies, naming them; runRecovered would catch a panic. A test
// that needs a rate stubs the converter. The live probes are opted in to the
// network and convert for real.
func init() {
	if netguard.LiveTestsAllowed() {
		return
	}
	flightCurrencyConverter = func(_ context.Context, amount float64, from, to string) (float64, string) {
		if from != to {
			fmt.Fprintf(os.Stderr, "test reached the live currency converter: %s -> %s; stub flightCurrencyConverter\n%s", from, to, debug.Stack())
			os.Exit(1)
		}
		return amount, to
	}
}
