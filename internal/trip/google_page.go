package trip

import (
	"context"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
)

// Which flight search of a composite trip command may ask Google Flights for
// the action's one results page (MIK-11488 RT.7). Each command is one user
// action; the search the user named gets the page, the others are priced by
// the other providers.

// planFlightContexts gives a trip plan's outbound, return and native
// round-trip searches their contexts. A round trip's page goes to its native
// round-trip search; a one-way plan's to its outbound.
func planFlightContexts(ctx context.Context, roundTrip bool) (out, ret, rt context.Context) {
	action := flights.WithGoogleGrant(noSavingsPass(ctx))
	other := flights.WithoutGooglePage(action)
	if roundTrip {
		return other, other, action
	}
	return action, other, other
}

// costFlightContexts gives a trip cost's outbound and return searches their
// contexts: the outbound gets the page.
func costFlightContexts(ctx context.Context) (out, ret context.Context) {
	action := flights.WithGoogleGrant(noSavingsPass(ctx))
	return action, flights.WithoutGooglePage(action)
}

// noSavingsPass keeps a plan's and a cost's flight searches from starting a
// savings pass: neither shows a saving, and the pass's own searches spend the
// providers' quota (MIK-11544).
func noSavingsPass(ctx context.Context) context.Context {
	return searchctx.SuppressSavingsPass(ctx)
}

// planFlightProviders is a plan's flight coverage: every provider of its
// outbound, return and round-trip searches, worst status first. The
// round-trip search is the one that asks Google, so it is included.
func planFlightProviders(out, ret, rt *models.FlightSearchResult) []models.ProviderStatus {
	return mergeFlightProviders(out, ret, rt)
}
