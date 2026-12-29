package flights

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// providerListAliases maps every accepted --provider spelling to its canonical
// name. The low-cost carriers come from lccRegistry (its aliases and display
// labels), so a carrier is named in one place only.
var providerListAliases = buildProviderAliases()

func buildProviderAliases() map[string]string {
	aliases := map[string]string{
		"skiplagged":   "skiplagged",
		"afklm":        "afklm",
		"af-klm":       "afklm",
		"airfranceklm": "afklm",
	}
	for alias, entry := range lccRegistry {
		aliases[alias] = strings.ToLower(strings.ReplaceAll(entry.name, " ", ""))
	}
	return aliases
}

// defaultMergeNames are the spellings of the default search, which merges
// Google Flights and Kiwi in one call and cannot be split.
var defaultMergeNames = []string{"default", "google", "google_flights", "kiwi"}

// ParseProviderList parses a --provider value into canonical provider names.
func ParseProviderList(raw string) ([]string, error) {
	var parts []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		if strings.TrimSpace(raw) != "" {
			return nil, fmt.Errorf("empty --provider list %q (valid: %s)", raw, strings.Join(validListProviders(), ", "))
		}
		return nil, nil
	}
	if len(parts) == 1 && parts[0] == "default" {
		return nil, nil
	}
	var out []string
	for _, p := range parts {
		if slices.Contains(defaultMergeNames, p) {
			return nil, fmt.Errorf("google and kiwi run together as the default search; omit --provider to use them, or list other providers")
		}
		name, ok := providerListAliases[p]
		if !ok {
			return nil, fmt.Errorf("unsupported provider %q (valid: %s)", p, strings.Join(validListProviders(), ", "))
		}
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out, nil
}

// ProviderNames is every flight source trvl ships, sorted: the two that run
// together as the default search, and each provider --provider accepts.
func ProviderNames() []string {
	names := append([]string{"google_flights", "kiwi"}, validListProviders()...)
	slices.Sort(names)
	return slices.Compact(names)
}

func validListProviders() []string {
	var names []string
	for _, n := range providerListAliases {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

// explicitProviderTimeout is the budget the caller or the environment set; ok
// is false when neither did and the defaults apply.
func explicitProviderTimeout(explicit time.Duration) (time.Duration, bool) {
	if explicit > 0 {
		return explicit, true
	}
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("TRVL_PROVIDER_TIMEOUT"))); err == nil && d > 0 {
		return d, true
	}
	return 0, false
}

// EffectiveProviderTimeout is the per-provider time budget: the explicit value
// when positive, else TRVL_PROVIDER_TIMEOUT, else today's 20 s.
func EffectiveProviderTimeout(explicit time.Duration) time.Duration {
	if d, ok := explicitProviderTimeout(explicit); ok {
		return d
	}
	return perProviderTimeout
}

// providerTimeoutKey names the budget for a cache key: an unset timeout leaves
// Google Flights unbounded, an explicit one (even a default-sized one) bounds it,
// so they are different searches.
func providerTimeoutKey(explicit time.Duration) string {
	if d, ok := explicitProviderTimeout(explicit); ok {
		return "explicit:" + d.String()
	}
	return "default"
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

// flightCurrencyConverter converts fares for the merge; a variable so tests
// stay offline. It is the converter the default search uses.
var flightCurrencyConverter currencyConverter = destinations.ConvertCurrency

// SearchProviders runs the named solo providers concurrently, each under its
// own timeout, and merges their flights. A provider that fails or times out
// keeps its typed status in ProviderStatuses and never discards the others'
// results; an error is returned only when every provider failed. One name is a
// list of one: its own result comes back with its fares converted into the
// ranking currency, held to the budget in that currency, and the fares that
// could not be converted listed apart in UnrankedFares; its order and
// statuses are the provider's. Each provider's budget is
// opts.ProviderTimeout (see EffectiveProviderTimeout).
func SearchProviders(ctx context.Context, names []string, origin, dest, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	ctx = withoutLateFares(ctx) // a named source is waited for
	// Read the seam once, on the caller's goroutine: a task that outlives its
	// timeout must not read the variable later.
	// A provider never gets the budget: the ceiling is in the ranking currency
	// and a provider would read it in its own. It is applied below, to fares
	// converted into the ranking currency.
	providerOpts := opts
	providerOpts.MaxPrice = 0
	solo := soloSearch
	tasks := make([]providerTask, len(names))
	for i, name := range names {
		tasks[i] = providerTask{name: name, run: func(ctx context.Context) providerOutcome {
			res, err := solo(ctx, name, origin, dest, date, providerOpts)
			if err != nil {
				return providerOutcome{
					status: models.ProviderStatus{ID: name, Name: name, Status: models.ClassifyProviderError(err), Error: err.Error(), Reason: models.ReasonOf(err)},
					err:    err,
				}
			}
			// Not every source takes every filter, so trvl holds its answer to them.
			res.Flights = filterFlightResults(res.Flights, providerOpts)
			status := models.ProviderStatus{ID: name, Name: name, Status: okOrNoHit(len(res.Flights)), Results: len(res.Flights), RetrievedAt: retrievedAtText(res.PageRetrievedAt)}
			if len(res.ProviderStatuses) > 0 {
				res.ProviderStatuses[0].Results = len(res.Flights)
				status = res.ProviderStatuses[0]
			}
			return providerOutcome{flights: res.Flights, status: status, succeeded: true, result: res}
		}}
	}

	outcomes := runProviderTasks(ctx, tasks, providerConcurrencyLimit, EffectiveProviderTimeout(opts.ProviderTimeout))

	// Fares come back in each provider's native currency; every one enters the
	// result through the same conversion into the ranking currency, the single
	// provider's too, and the budget is held to the converted fare.
	intake := newFareIntake(ctx, RankingCurrency(opts))
	if len(outcomes) == 1 && outcomes[0].result != nil {
		answer := *outcomes[0].result
		if st := outcomes[0].status; len(answer.ProviderStatuses) == 0 && st.RetrievedAt != "" {
			answer.ProviderStatuses = []models.ProviderStatus{st} // the age of a kept answer
		}
		ranked, implRanked := dropImplausible(intake.take(answer.Flights), origin, dest, opts.ReturnDate)
		var implApart map[string]int
		intake.unranked, implApart = dropImplausible(intake.unranked, origin, dest, opts.ReturnDate)
		answer.Flights = withinBudget(ranked, opts)
		answer.Count = len(answer.Flights)
		shown, omitted := intake.shownApart(opts)
		answer.UnrankedFares = append(answer.UnrankedFares, shown...)
		answer.UnrankedOmitted += omitted
		answer.ImplausibleDropped = sumDrops(answer.ImplausibleDropped, implRanked, implApart)
		answer.BudgetNote = budgetNote(opts, intake.cur, plausibleDistinct(ranked, origin, dest, opts.ReturnDate), answer.Count)
		answer.CurrencyNote = intake.currencyNote()
		return labelFlightLinks(&answer, nil)
	}

	result := &models.FlightSearchResult{TripType: "one_way"}
	if opts.ReturnDate != "" {
		result.TripType = "round_trip"
	}
	var firstErr error
	for _, out := range outcomes {
		if out.result != nil && len(out.result.ProviderStatuses) > 0 {
			result.ProviderStatuses = append(result.ProviderStatuses, out.result.ProviderStatuses...)
		} else {
			result.ProviderStatuses = append(result.ProviderStatuses, out.status)
		}
		result.Flights = append(result.Flights, intake.take(out.flights)...)
		// A provider's own fares shown apart are carried into the merge.
		if out.result != nil {
			intake.unranked = append(intake.unranked, out.result.UnrankedFares...)
		}
		if out.succeeded {
			result.Success = true
		} else if firstErr == nil {
			firstErr = out.err
		}
	}
	ranked, implRanked := dropImplausible(result.Flights, origin, dest, opts.ReturnDate)
	var implApart map[string]int
	intake.unranked, implApart = dropImplausible(intake.unranked, origin, dest, opts.ReturnDate)
	result.ImplausibleDropped = sumDrops(implRanked, implApart)
	result.Flights = withinBudget(ranked, opts)
	result.UnrankedFares, result.UnrankedOmitted = intake.shownApart(opts)
	result.BudgetNote = budgetNote(opts, intake.cur, plausibleDistinct(ranked, origin, dest, opts.ReturnDate), len(result.Flights))
	result.CurrencyNote = intake.currencyNote()
	sortFlightResults(result.Flights, opts.SortBy)
	result.Count = len(result.Flights)
	result.Completeness = models.ComputeCompleteness(result.ProviderStatuses)
	if !result.Success {
		if firstErr == nil {
			firstErr = fmt.Errorf("no provider answered")
		}
		result.Error = firstErr.Error()
		if len(outcomes) == 1 {
			return result, firstErr
		}
		return result, fmt.Errorf("every provider failed: %w", firstErr)
	}
	return labelFlightLinks(result, nil)
}
