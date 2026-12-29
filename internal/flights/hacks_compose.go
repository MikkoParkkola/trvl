package flights

import (
	"cmp"
	"context"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// answerTime is how long a search and its savings pass aim to take together. A
// pass gets what the search left of it, but at least leastSavingsTime: the
// detectors that need no search, and the nearby days asked during the search,
// answer in less. "trvl hacks" runs every detector to its end.
const (
	answerTime       = 8 * time.Second
	leastSavingsTime = time.Second
)

// savingsTime is the pass's share of answerTime for a search that began then.
func savingsTime(began time.Time) time.Duration {
	return min(answerTime, max(leastSavingsTime, answerTime-time.Since(began)))
}

// HackComposeRequest is the route/baseline the savings engine evaluates. It is
// deliberately built from primitives + models types so the flights package does
// not depend on the hacks package (the hacks detectors import flights, so the
// dependency must point one way only).
type HackComposeRequest struct {
	Origin      string
	Destination string
	Date        string
	ReturnDate  string
	Currency    string
	NaivePrice  float64
	CarryOnOnly bool
	Passengers  int
	Search      SearchOptions // the user's own search, repeated by the detectors
	// NearbyDays waits for the fares of the days around Date (NearbyDayFares),
	// asked while the search itself ran. nil when they were not asked.
	NearbyDays func(ctx context.Context) []models.FlightResult
}

// composeHackSaving is the savings-engine seam. It is nil until the hacks package
// wires it via RegisterHackComposer in its init(), which inverts the import cycle
// (hacks imports flights, not the reverse). Tests override it directly.
var composeHackSaving func(ctx context.Context, req HackComposeRequest) *models.HackSaving

// RegisterHackComposer wires the travel-hacks savings engine into flight search.
// Called once from the hacks package init(). Passing nil disables auto-compose.
func RegisterHackComposer(fn func(ctx context.Context, req HackComposeRequest) *models.HackSaving) {
	composeHackSaving = fn
}

// cheapestFare returns the lowest strictly-positive price across the naive
// flights and the currency of that same flight, or 0 when none are priced. A
// flight without a currency has the requested one, else EUR.
func cheapestFare(flights []models.FlightResult, requested string) (float64, string) {
	best, currency := 0.0, ""
	for _, f := range flights {
		if f.Price > 0 && (best == 0 || f.Price < best) {
			best, currency = f.Price, f.Currency
		}
	}
	return best, cmp.Or(currency, requested, "EUR")
}

// flightSavingsOff reports whether a flight search attaches no saving: its
// caller did not ask for one, or savings are off (searchctx.SavingsOff).
// In-flight sharing and the memo key on it, so a result without a saving
// never reaches a search that shows one.
func flightSavingsOff(ctx context.Context, noHacks bool) bool {
	return !searchctx.SavingsWanted(ctx) || searchctx.SavingsOff(ctx, noHacks)
}

// attachFlightHackSaving runs the savings engine against a completed naive
// search and, when a genuinely cheaper synthesized option exists, attaches the
// single best one to result.HackSaving. The naive Flights are never modified.
//
// It is a no-op when the engine is unwired (composeHackSaving == nil), when
// the caller did not ask for savings (searchctx.WantSavings), when hacks are
// opted out (opts.NoHacks), when the search is a nested
// detector-initiated search (re-entrancy guard), when the result is not a
// successful priced search, or when the naive cheapest price is unknown.
func attachFlightHackSaving(ctx context.Context, result *models.FlightSearchResult, origin, destination, date string, opts SearchOptions) {
	if composeHackSaving == nil || result == nil || !result.Success {
		return
	}
	if flightSavingsOff(ctx, opts.NoHacks) {
		return
	}
	naive, currency := cheapestFare(result.Flights, opts.Currency)
	if naive <= 0 {
		return
	}

	req := HackComposeRequest{
		Origin:      origin,
		Destination: destination,
		Date:        date,
		ReturnDate:  opts.ReturnDate,
		Currency:    currency,
		CarryOnOnly: opts.CarryOnBags > 0 && opts.CheckedBags == 0,
		NaivePrice:  naive,
		Passengers:  opts.Adults,
		Search:      opts,
	}
	began := time.Now()
	if early, ok := ctx.Value(nearbyDaysKey{}).(earlySavings); ok {
		began, req.NearbyDays = early.began, early.nearbyDays
	}

	// Bound the engine and start a savings pass on the bounded context: the
	// detectors' own flight and ground searches see the shared marker, start no
	// pass of their own, and share one memo whose calls run within the budget.
	tctx, cancel := context.WithTimeout(ctx, savingsTime(began))
	defer cancel()
	// Skiplagged takes longer than the pass has, so the pass leaves it alone.
	hctx := disableSkiplaggedOneWay(searchctx.StartSavingsPass(tctx))

	if saving := composeHackSaving(hctx, req); saving != nil {
		result.HackSaving = saving
	}
	// The pass's searches ask Google nothing (MIK-11488 RT.7): say so, as a
	// skipped entry that the completeness count leaves alone.
	result.ProviderStatuses = append(result.ProviderStatuses, models.ProviderStatus{
		ID: "google_flights_alternatives", Name: "Alternatives", Status: models.StatusSkipped,
		FixHintCode: models.FixHintGoogleNotAsked, FixHint: alternativesNotAskedNote,
	})
}
