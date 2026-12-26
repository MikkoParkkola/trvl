package flights

import (
	"context"
	"errors"
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// lccSearcher is the shared signature of the direct low-cost-carrier one-way
// search functions (Ryanair, Wizz Air, Transavia, easyJet, Vueling, Norwegian). Each returns a flat
// slice of one-way FlightResults for a single date.
type lccSearcher func(ctx context.Context, origin, destination, date, currency string, opts SearchOptions) ([]models.FlightResult, error)

// lccRegistry maps an accepted `--provider` name to its display label and
// one-way search function. Aliases (e.g. "wizz") point at the same entry.
var lccRegistry = map[string]struct {
	name   string
	search lccSearcher
}{
	"ryanair":   {"Ryanair", SearchRyanair},
	"wizzair":   {"Wizz Air", SearchWizzair},
	"wizz":      {"Wizz Air", SearchWizzair},
	"transavia": {"Transavia", SearchTransavia},
	"easyjet":   {"easyJet", SearchEasyjet},
	"vueling":   {"Vueling", SearchVueling},
	"vy":        {"Vueling", SearchVueling},
	"norwegian": {"Norwegian", SearchNorwegian},
	"dy":        {"Norwegian", SearchNorwegian},
}

// SearchLowCostCarrier runs a single low-cost carrier as an explicitly
// selectable provider, composing a genuine return ticket (two one-way legs)
// when opts.ReturnDate is set. The provider name must be one of the keys in
// lccRegistry; an unrecognised name is rejected with a clear error.
func SearchLowCostCarrier(ctx context.Context, provider, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	entry, ok := lccRegistry[provider]
	if !ok {
		return nil, fmt.Errorf("unrecognised low-cost carrier provider %q", provider)
	}
	return labelFlightLinks(searchSingleLCC(ctx, entry.name, entry.search, origin, destination, date, opts))
}

// forParty turns fares a source states for one person into the total for the
// party: every money field a row carries.
func forParty(rows []models.FlightResult, party int) []models.FlightResult {
	n := float64(party)
	for i := range rows {
		rows[i].Price *= n
		rows[i].OriginalPrice *= n
		rows[i].ComparablePrice *= n
	}
	return rows
}

// errPartyPrice is why a source sits out a search for two or more adults: a
// price of unknown meaning must not be ranked against totals.
var errPartyPrice = errors.New("its answer does not say whether a price is for one traveller or for all; search with 1 adult")

func partyPriceSkip(id, name string) models.ProviderStatus {
	return models.ProviderStatus{ID: id, Name: name, Status: models.StatusSkipped, Error: errPartyPrice.Error()}
}

// labelFlightLinks labels the booking links of a result on its way out of a
// public search (MIK-11197). Idempotent; a nil result is passed through.
func labelFlightLinks(res *models.FlightSearchResult, err error) (*models.FlightSearchResult, error) {
	if res != nil {
		models.AnnotateFlightBookingURLKinds(res.Flights)
		models.AnnotateFlightBookingURLKinds(res.UnrankedFares)
	}
	return res, err
}

// searchSingleLCC exposes one low-cost carrier as an explicitly selectable
// provider (`--provider ryanair`, etc.).
//
// Low-cost carriers publish no discounted round-trip fare — a return is simply
// two independent one-way tickets — so a round-trip request (opts.ReturnDate
// set) is composed honestly from an outbound and an inbound one-way search into
// FareSplitTickets itineraries with both legs Direction-tagged and a warning
// that the two are booked separately. This is genuine return-ticket data, never
// a bare one-way silently returned for a round-trip request. A one-way request
// wraps the single-leg results directly.
//
// Unlike the silently-skipped fan-out path, an explicit provider request
// surfaces the carrier's own error (e.g. an unconfigured opt-in key) rather than
// an empty result, so the user always learns why nothing came back.
func searchSingleLCC(ctx context.Context, name string, search lccSearcher, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	currency := opts.Currency
	if currency == "" {
		// LCC endpoints require an explicit currency; EUR matches the default
		// the optimizer normalises every candidate to.
		currency = "EUR"
	}

	// Per-leg searches are one-way: clear ReturnDate (the carriers reject a
	// round-trip request directly) and FirstResult (we must keep enough cheapest
	// options from each direction to pair before collapsing to one).
	legOpts := opts
	legOpts.ReturnDate = ""
	legOpts.FirstResult = false

	outbound, err := search(ctx, origin, destination, date, currency, legOpts)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	outbound = keepFittingLegs(outbound, legOpts)

	flights := outbound
	tripType := "one_way"
	var dropped map[string]int
	if opts.ReturnDate != "" {
		tripType = "round_trip"
		backOpts := legOpts.wayBack()
		inbound, inErr := search(ctx, destination, origin, opts.ReturnDate, currency, backOpts)
		if inErr != nil {
			return nil, fmt.Errorf("%s inbound %s->%s: %w", name, destination, origin, inErr)
		}
		flights, _, dropped = composePlausibleRoundTrips(outbound, keepFittingLegs(inbound, backOpts), opts, origin, destination)
	} else {
		// One-way: honour the caller's requested sort over the provider's order.
		sortFlightResults(flights, opts.SortBy)
		flights, dropped = dropImplausible(flights, origin, destination, "")
	}

	status := models.ProviderStatus{
		ID:      name,
		Name:    name,
		Status:  okOrNoHit(len(flights)),
		Results: len(flights),
	}

	result := &models.FlightSearchResult{
		Success:          true,
		Count:            len(flights),
		TripType:         tripType,
		Flights:          flights,
		ProviderStatuses: []models.ProviderStatus{status},
	}
	result.ImplausibleDropped = dropped
	return result, nil
}
