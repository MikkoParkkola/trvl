package destinations

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// enrichTimeout bounds a search-footer enrichment so a slow free API
// never drags out a flight/hotel/ground search.
const enrichTimeout = 8 * time.Second

// UnavailableNote is the Note of the placeholder returned when enrichment failed; the cause is not known here.
const UnavailableNote = "Destination info unavailable right now."

// Lookup is how StartEnrich gets its facts: GetDestinationInfo, or a stand-in in tests.
type Lookup func(ctx context.Context, location string, dates models.DateRange) (*models.DestinationInfo, error)

// StartEnrich starts looking up destination intelligence (weather, safety,
// holidays, currency, country facts) for a search and returns two functions:
// wait gives the answer, stop ends a lookup that is no longer wanted.
//
// A search starts it first, because the facts do not depend on the results:
// asked for afterwards, they delay a finished answer. It is additive:
//
//   - context-gated: a blank location gives nil without any network call
//   - bounded: capped by an 8s timeout regardless of the caller's context
//   - degrading in the open: any error (geocode miss, API down, deadline) gives a placeholder
//     whose Note says the section is unavailable, so a missing section is never silent
//
// It never fails the core search: a missing field is honest absence, not a
// fabricated value.
func StartEnrich(ctx context.Context, location string, dates models.DateRange, lookup Lookup) (wait func() *models.DestinationInfo, stop context.CancelFunc) {
	if strings.TrimSpace(location) == "" {
		return func() *models.DestinationInfo { return nil }, func() {}
	}
	ctx, stop = context.WithTimeout(ctx, enrichTimeout)
	wait = sync.OnceValue(func() *models.DestinationInfo {
		info, err := lookup(ctx, location, dates)
		if err != nil {
			return &models.DestinationInfo{Location: location, Note: UnavailableNote}
		}
		return info
	})
	go wait()
	return wait, stop
}
