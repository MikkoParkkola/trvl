package flights

import "context"

// prefetchCtxKey marks a context as belonging to a prefetch (also any nested)
// search so speculative prefetch does not recurse.
type prefetchCtxKey struct{}

func prefetchDisabled(ctx context.Context) bool {
	return ctx.Value(prefetchCtxKey{}) != nil
}

// dateSweepCtxKey marks the per-day searches of a date sweep (SearchDates).
type dateSweepCtxKey struct{}

func withDateSweep(ctx context.Context) context.Context {
	// A search already inside a sweep joins it: its stop list is the one the
	// sweep's days wrote to, so a refusal stays remembered.
	if stopsOf(ctx) == nil {
		ctx = context.WithValue(ctx, sweepStopsKey{}, &sweepStops{by: map[string]sweepStop{}})
	}
	return context.WithValue(ctx, dateSweepCtxKey{}, struct{}{})
}

func inDateSweep(ctx context.Context) bool {
	return ctx.Value(dateSweepCtxKey{}) != nil
}

// WithDateSweep marks ctx as one date sweep for a caller outside this package
// (the trip optimizer) whose own searches belong to the same sweep: they skip
// Google and share the sweep's stop list. SearchDates reuses the list.
func WithDateSweep(ctx context.Context) context.Context { return withDateSweep(ctx) }

// InDateSweep reports whether ctx carries the sweep marker.
func InDateSweep(ctx context.Context) bool { return inDateSweep(ctx) }

// roundTripLegCtxKey marks the one-way leg searches of a round trip. They do
// not ask Google: the round trip's one Google page is its native round-trip
// page, and pages sent seconds apart are bot-checked (MIK-11488 RT.1).
type roundTripLegCtxKey struct{}

func withRoundTripLeg(ctx context.Context) context.Context {
	return context.WithValue(ctx, roundTripLegCtxKey{}, struct{}{})
}

func inRoundTripLeg(ctx context.Context) bool {
	return ctx.Value(roundTripLegCtxKey{}) != nil
}

// roundTripLegNote is the Google status of a round trip's leg search.
const roundTripLegNote = "not asked: one Google page per search, and this round trip's page is its native round-trip page (see that status)"

// googleSkipped reports a search that must not ask Google Flights: a prefetch
// warm, one day of a date sweep, or a round trip's one-way leg. The results
// page is not cached and costs one request per search, so a warm or a 31-day
// sweep would spend the page budget that a user's own searches need, and a
// round trip already spent its one page on the native round-trip page.
func googleSkipped(ctx context.Context) bool {
	return prefetchDisabled(ctx) || inDateSweep(ctx) || inRoundTripLeg(ctx)
}
