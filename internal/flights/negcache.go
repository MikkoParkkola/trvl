package flights

import (
	"context"
	"strconv"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/cache"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// rememberNoFlights runs a live carrier search and remembers a CLEAN
// no-result (succeeded with zero flights) under key. An error, timeout,
// rate-limit or skip is never remembered. Reading the memory is carrierTask's
// job, done before the provider's timer starts.
func rememberNoFlights(key string, run func(context.Context) providerOutcome) func(context.Context) providerOutcome {
	return func(ctx context.Context) providerOutcome {
		out := run(ctx)
		if negCacheEnabled() && out.succeeded && len(out.flights) == 0 {
			flightNegCache.Mark(key)
		}
		return out
	}
}

// negCacheHit is the answer for a remembered "no flights".
func negCacheHit(provider string) providerOutcome {
	return providerOutcome{
		succeeded: true,
		cached:    true,
		status: models.ProviderStatus{
			ID:      provider,
			Name:    provider,
			Status:  models.StatusCheckedNoHit,
			Results: 0,
		},
	}
}

// carrierTask is a point-to-point carrier's task. A request the carrier cannot
// serve, or one with a remembered "no flights", is answered locally (see
// runProviderTasks): the first reads as the carrier's own skip, the second
// is resolved now so it never runs against the provider's deadline.
func carrierTask(name string, eligible bool, origin, destination, date string, adults int, run func(context.Context) providerOutcome) providerTask {
	if !eligible {
		return providerTask{name: name, local: true, run: run}
	}
	key := flightNegKey(name, origin, destination, date, adults)
	if negCacheEnabled() && flightNegCache.Seen(key) {
		return providerTask{name: name, local: true, run: func(context.Context) providerOutcome { return negCacheHit(name) }}
	}
	return providerTask{name: name, run: rememberNoFlights(key, run)}
}

// flightNegKey is per exact date and party size: a route with no flight on
// the 15th may fly on the 16th, and a flight sold out for nine may have seats
// for one.
func flightNegKey(provider, origin, destination, date string, adults int) string {
	return cache.NegativeKey(provider, origin, destination, date) + "|" + strings.TrimSpace(date) + "|a=" + strconv.Itoa(adults)
}
