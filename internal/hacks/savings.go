package hacks

import (
	"context"
	"math"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// DetectFunc is the detector seam used by the auto-compose savings engine.
// Production passes nil (BestSaving falls back to DetectAll); tests inject a
// deterministic detector so the savings-surfacing behaviour can be proven
// offline without any network fan-out.
type DetectFunc func(ctx context.Context, in DetectorInput) []Hack

// isMoney reports whether v is a usable, finite, strictly-positive monetary
// amount. NaN and +Inf are rejected here so a poisoned detector value can never
// reach the JSON headline (encoding/json cannot marshal non-finite floats). The
// v > 0 test already excludes NaN and negatives; the IsInf test rules out +Inf.
func isMoney(v float64) bool {
	return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v)
}

// BestSaving runs the hack detectors against the same route/date/naive-price as
// a just-completed naive search and returns the single best money-saving option,
// or nil when no detector yields a genuinely cheaper result.
//
// It is the integration point that makes savings a default outcome of flight and
// ground searches rather than a separate opt-in command. Honest by construction:
//
//   - requires a positive NaivePrice baseline and a valid route;
//   - only applies a hack from the same kind of search (flight or ground)
//     as the baseline, so a flight-fare saving never lands on a bus fare;
//   - never trusts the saving a hack claims: settle takes the hack's price from
//     the user's fare, and drops one that is dearer or in another currency;
//   - preserves the winning detector's Risks verbatim (hidden-city / throwaway
//     caveats are never stripped).
//
// BestSaving respects ctx cancellation; callers should pass a timeout-scoped
// context so a slow detector never blocks the naive results.
func BestSaving(ctx context.Context, in DetectorInput, detect DetectFunc) *models.HackSaving {
	if detect == nil {
		// BestSaving picks a single best saving, so a short sweep simply has
		// fewer candidates to choose from; there is no partial answer to
		// mis-present. The completeness flag is dropped deliberately.
		detect = func(ctx context.Context, in DetectorInput) []Hack {
			found, _ := DetectAll(ctx, in)
			return found
		}
	}
	if !isMoney(in.NaivePrice) || !in.valid() {
		return nil
	}

	// settle works each saving out from the price; a tip has none.
	var best *Hack
	for _, h := range settle(in, detect(ctx, in)) {
		// Another kind of search prices something else (a hotel night, say), so
		// its hack is no answer here (#815). An unstamped one counts as a flight.
		if h.basis != in.search || h.Savings <= 0 {
			continue
		}
		if best == nil || h.Price < best.Price {
			best = &h
		}
	}
	if best == nil {
		return nil
	}

	s := &models.HackSaving{
		Type:        best.Type,
		Title:       best.Title,
		Description: best.Description,
		Price:       best.Price,
		NaivePrice:  in.NaivePrice,
		Savings:     best.Savings,
		SavingsPct:  math.Round(best.Savings/in.NaivePrice*1000) / 10,
		Currency:    in.target(),
		Risks:       best.Risks,
		Steps:       best.Steps,
		Citations:   best.Citations,
	}
	if len(best.ConcreteCandidates) > 0 {
		s.Candidates = append([]models.FlightResult(nil), best.ConcreteCandidates...)
	}
	return s
}
