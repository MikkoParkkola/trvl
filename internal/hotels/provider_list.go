package hotels

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Source ids that are not plain table entries of hotelAuxSources.
const (
	hotelGoogleID   = "google_hotels"
	hotelExpediaID  = "expedia"
	hotelExternalID = "external"
)

// hotelAuxSource is one keyless auxiliary source of a hotel search.
type hotelAuxSource struct {
	id, name, source string
	search           func(context.Context, string, HotelSearchOptions) ([]models.HotelResult, error)
}

// hotelAuxSources is the single inventory of the keyless auxiliary sources:
// searchHotelsCore registers them and ParseHotelProviders validates against
// them. It is a function, read per search, so a test that replaces a source
// function (SearchBooking) is honoured. Every one is non-fatal: a failure logs a
// warning and contributes zero results. Booking.com uses AWS WAF, so its
// failures are expected and the search falls back to the other sources.
func hotelAuxSources() []hotelAuxSource {
	return []hotelAuxSource{
		{"trivago", "Trivago", "", SearchTrivago},
		// HomeToGo vacation-rental aggregator (Airbnb/Vrbo/Booking + local hosts).
		{"hometogo", "HomeToGo", "hometogo", SearchHomeToGo},
		// Mid-term / furnished-rental sources for monthly stays.
		{"uniplaces", "Uniplaces", "uniplaces", SearchUniplaces},
		{"wunderflats", "Wunderflats", "wunderflats", SearchWunderflats},
		{"housinganywhere", "HousingAnywhere", "housinganywhere", SearchHousingAnywhere},
		{"landing", "Landing", "landing", SearchLanding},
		{"spotahome", "Spotahome", "spotahome", SearchSpotahome},
		{"flatio", "Flatio", "flatio", SearchFlatio},
		{"blueground", "Blueground", "blueground", SearchBlueground},
		// Agoda OTA hotel search (GraphQL citySearch, no key or cookies).
		{"agoda", "Agoda", "agoda", SearchAgoda},
		{"booking", "Booking.com", "booking.com", SearchBooking},
	}
}

// hotelAnyplaceID is still accepted by --provider so that old scripts keep
// working. Anyplace no longer gives its apartments to a plain request, so no
// search asks it, and a search that names it says so.
const hotelAnyplaceID = "anyplace"

func anyplaceTask() hotelAuxTask {
	return hotelAuxTask{id: hotelAnyplaceID, name: "Anyplace", run: func(context.Context) hotelAuxOutcome {
		return hotelAuxOutcome{statuses: []models.ProviderStatus{{
			ID:      hotelAnyplaceID,
			Name:    "Anyplace",
			Status:  models.StatusDisabled,
			Error:   "trvl can no longer read Anyplace's listings",
			FixHint: "leave this source out",
		}}}
	}}
}

// hotelProviderIDs are the sources offered for a --provider list. The parser also
// accepts hotelAnyplaceID, for old scripts.
func hotelProviderIDs() []string {
	ids := []string{hotelGoogleID}
	for _, src := range hotelAuxSources() {
		ids = append(ids, src.id)
	}
	return append(ids, hotelExpediaID, hotelExternalID)
}

// ParseHotelProviders parses a --provider list of source ids. Empty means every
// source. "google" is accepted for google_hotels. A value with only delimiters
// is an error, not "every source".
func ParseHotelProviders(raw string) ([]string, error) {
	valid := hotelProviderIDs()
	var out []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if p == "google" {
			p = hotelGoogleID
		}
		if p != hotelAnyplaceID && !slices.Contains(valid, p) {
			return nil, fmt.Errorf("unsupported provider %q (valid: %s)", p, strings.Join(valid, ", "))
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	if len(out) == 0 && strings.TrimSpace(raw) != "" {
		return nil, fmt.Errorf("empty --provider list %q (valid: %s)", raw, strings.Join(valid, ", "))
	}
	return out, nil
}

// providerWanted reports whether a search with this selection runs the source.
// No selection runs every source.
func providerWanted(selected []string, id string) bool {
	return len(selected) == 0 || slices.Contains(selected, id)
}

// providerAuxTasks keeps the auxiliary sources a --provider selection names.
func providerAuxTasks(tasks []hotelAuxTask, selected []string) []hotelAuxTask {
	if len(selected) == 0 {
		return tasks
	}
	return slices.DeleteFunc(tasks, func(task hotelAuxTask) bool { return !slices.Contains(selected, task.id) })
}

// sortedProviders is a sorted copy, so list order never splits a cache key.
func sortedProviders(selected []string) []string {
	if len(selected) == 0 {
		return nil
	}
	out := slices.Clone(selected)
	slices.Sort(out)
	return out
}

// explicitHotelProviderTimeout is the budget the caller or the environment set;
// ok is false when neither did and the defaults apply.
func explicitHotelProviderTimeout(opts HotelSearchOptions) (time.Duration, bool) {
	if opts.ProviderTimeout > 0 {
		return opts.ProviderTimeout, true
	}
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("TRVL_PROVIDER_TIMEOUT"))); err == nil && d > 0 {
		return d, true
	}
	return 0, false
}

// explicitOK keeps only the "was a timeout set" half of explicitHotelProviderTimeout.
func explicitOK(_ time.Duration, ok bool) bool { return ok }

// effectiveHotelProviderTimeout is the per-provider budget: the explicit one,
// else today's auxiliary budget.
func effectiveHotelProviderTimeout(opts HotelSearchOptions) time.Duration {
	if d, ok := explicitHotelProviderTimeout(opts); ok {
		return d
	}
	return hotelAuxProviderTimeout
}

// hotelTimedOut reports whether any status of an outcome is a timeout.
func hotelTimedOut(outcome hotelAuxOutcome) bool {
	for _, st := range outcome.statuses {
		if st.Status == models.StatusTimeout {
			return true
		}
	}
	return false
}
