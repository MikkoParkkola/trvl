package trip

import "context"

// Which flight search of a composite trip command may ask Google Flights for
// the action's one results page (MIK-11488 RT.7).

// planFlightContexts gives a trip plan's outbound, return and native
// round-trip searches their contexts.
func planFlightContexts(ctx context.Context, roundTrip bool) (out, ret, rt context.Context) {
	return ctx, ctx, ctx
}

// costFlightContexts gives a trip cost's outbound and return searches their
// contexts.
func costFlightContexts(ctx context.Context) (out, ret context.Context) {
	return ctx, ctx
}

// cheapestPrice prices one multi-city leg; tests replace it.
var cheapestPrice = fetchCheapestPriceWithClient
