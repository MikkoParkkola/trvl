package hotels

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// hotelProviderIDs are the source ids a --provider list may name: Google Hotels
// plus every auxiliary source of a search.
var hotelProviderIDs = []string{
	"google_hotels", "trivago", "hometogo", "anyplace", "uniplaces", "wunderflats",
	"housinganywhere", "landing", "spotahome", "flatio", "blueground", "agoda",
	"expedia", "booking", "external",
}

// ParseHotelProviders parses a --provider list of source ids. Empty means every
// source. "google" is accepted for google_hotels.
func ParseHotelProviders(raw string) ([]string, error) {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if p == "google" {
			p = "google_hotels"
		}
		if !slices.Contains(hotelProviderIDs, p) {
			return nil, fmt.Errorf("unsupported provider %q (valid: %s)", p, strings.Join(hotelProviderIDs, ", "))
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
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

// effectiveHotelProviderTimeout is the per-provider budget: the explicit one,
// else today's auxiliary budget.
func effectiveHotelProviderTimeout(opts HotelSearchOptions) time.Duration {
	if d, ok := explicitHotelProviderTimeout(opts); ok {
		return d
	}
	return hotelAuxProviderTimeout
}
