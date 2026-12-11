package flights

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// providerListAliases maps every accepted --provider spelling to its canonical
// name. The canonical names are the solo providers a list may combine.
var providerListAliases = map[string]string{
	"skiplagged":   "skiplagged",
	"afklm":        "afklm",
	"af-klm":       "afklm",
	"airfranceklm": "afklm",
	"ryanair":      "ryanair",
	"wizzair":      "wizzair",
	"wizz":         "wizzair",
	"transavia":    "transavia",
	"easyjet":      "easyjet",
	"vueling":      "vueling",
	"vy":           "vueling",
	"norwegian":    "norwegian",
	"dy":           "norwegian",
}

// defaultMergeNames are the spellings of the default search, which merges
// Google Flights and Kiwi in one call and cannot be split.
var defaultMergeNames = []string{"default", "google", "google_flights", "kiwi"}

// ParseProviderList parses a --provider value. Empty means the default search.
// A single value is returned as typed (lower-cased) for the caller's solo
// switch to judge; two or more are validated and canonicalised so a list can
// only name solo providers.
func ParseProviderList(raw string) ([]string, error) {
	var parts []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) <= 1 {
		return parts, nil
	}
	var out []string
	for _, p := range parts {
		if slices.Contains(defaultMergeNames, p) {
			return nil, fmt.Errorf("google and kiwi run together as the default search; omit --provider to use them, or list other providers")
		}
		name, ok := providerListAliases[p]
		if !ok {
			return nil, fmt.Errorf("unsupported provider %q (valid: %s)", p, strings.Join(ValidListProviders(), ", "))
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

// ValidListProviders returns the canonical provider names a list may combine.
func ValidListProviders() []string {
	var names []string
	for _, n := range providerListAliases {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

// EffectiveProviderTimeout is the per-provider time budget: the explicit value
// when positive, else TRVL_PROVIDER_TIMEOUT, else today's 20 s.
func EffectiveProviderTimeout(explicit time.Duration) time.Duration {
	if explicit > 0 {
		return explicit
	}
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("TRVL_PROVIDER_TIMEOUT"))); err == nil && d > 0 {
		return d
	}
	return perProviderTimeout
}

// soloSearch runs one canonical solo provider. A variable so tests stay offline.
var soloSearch = func(ctx context.Context, name, origin, dest, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	switch name {
	case "skiplagged":
		return SearchSkiplagged(ctx, origin, dest, date, opts)
	case "afklm":
		return SearchAFKLM(ctx, origin, dest, date, opts)
	default:
		return SearchLowCostCarrier(ctx, name, origin, dest, date, opts)
	}
}

// SearchProviders runs the named solo providers concurrently, each under its
// own timeout, and merges their flights. A provider that fails or times out
// keeps its typed status in ProviderStatuses and never discards the others'
// results; an error is returned only when every provider failed.
func SearchProviders(ctx context.Context, names []string, origin, dest, date string, opts SearchOptions, timeout time.Duration) (*models.FlightSearchResult, error) {
	tasks := make([]providerTask, len(names))
	for i, name := range names {
		tasks[i] = providerTask{name: name, run: func(ctx context.Context) providerOutcome {
			res, err := soloSearch(ctx, name, origin, dest, date, opts)
			if err != nil {
				return providerOutcome{
					status: models.ProviderStatus{ID: name, Name: name, Status: models.ClassifyProviderError(err), Error: err.Error()},
					err:    err,
				}
			}
			out := providerOutcome{flights: res.Flights, succeeded: true}
			if len(res.ProviderStatuses) > 0 {
				out.status = res.ProviderStatuses[0]
			} else {
				out.status = models.ProviderStatus{ID: name, Name: name, Status: okOrNoHit(len(res.Flights)), Results: len(res.Flights)}
			}
			out.status.ID = name
			return out
		}}
	}

	outcomes := runProviderTasks(ctx, tasks, providerConcurrencyLimit, EffectiveProviderTimeout(timeout))

	result := &models.FlightSearchResult{TripType: "one_way"}
	if opts.ReturnDate != "" {
		result.TripType = "round_trip"
	}
	var firstErr error
	for _, out := range outcomes {
		result.ProviderStatuses = append(result.ProviderStatuses, out.status)
		result.Flights = append(result.Flights, out.flights...)
		if out.succeeded {
			result.Success = true
		} else if firstErr == nil {
			firstErr = out.err
		}
	}
	sortFlightResults(result.Flights, opts.SortBy)
	result.Count = len(result.Flights)
	if !result.Success {
		if firstErr == nil {
			firstErr = fmt.Errorf("no provider answered")
		}
		result.Error = firstErr.Error()
		return result, fmt.Errorf("every provider failed: %w", firstErr)
	}
	return result, nil
}
