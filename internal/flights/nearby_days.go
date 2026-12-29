package flights

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// nearbyDays is how many days either side of the asked day are looked at. Kiwi
// takes no more in one search.
const nearbyDays = 3

// askNearbyDays is NearbyDayFares; tests replace it.
var askNearbyDays = NearbyDayFares

// NearbyDayFares asks Kiwi, in one search, for the cheapest trips leaving up to
// nearbyDays before or after date, with the same options and the same number of
// days away. It returns nil when Kiwi cannot hold the options or fails.
func NearbyDayFares(ctx context.Context, client *batchexec.Client, origin, destination, date string, opts SearchOptions) []models.FlightResult {
	oneWay := opts
	oneWay.ReturnDate = ""
	day, err := models.ParseDate(date)
	if err != nil || !kiwiSearchEligible(client, oneWay) || flightBreaker.Tripped("kiwi") {
		return nil
	}
	currency := RankingCurrency(opts)
	opts.SortBy = models.SortCheapest
	first, away := day, 0
	if opts.ReturnDate == "" {
		opts.DepartureFlexDays = nearbyDays
	} else {
		back, err := models.ParseDate(opts.ReturnDate)
		if err != nil {
			return nil
		}
		away = int(back.Sub(day).Hours() / 24)
		if first = day.AddDate(0, 0, -nearbyDays); first.Before(time.Now()) {
			first = time.Now()
		}
		// Kiwi counts nights at the destination: one less after a night flight.
		opts.kiwiStays = &kiwiStays{lastDay: day.AddDate(0, 0, nearbyDays).Format("02/01/2006"), minNights: max(0, away-1), maxNights: away}
	}
	ctx, cancel := context.WithTimeout(ctx, EffectiveProviderTimeout(opts.ProviderTimeout))
	defer cancel()
	rows, err := SearchKiwiFlights(ctx, strings.ToUpper(origin), strings.ToUpper(destination), first.Format(time.DateOnly), currency, opts)
	if err != nil {
		slog.Debug("kiwi: nearby days not answered", "error", logredact.Err(err))
		return nil
	}
	if opts.ReturnDate != "" { // the stop limit holds for each way, not their sum
		rows = filterNativeStops(rows, opts.MaxStops, rowCauses{})
		opts.MaxStops = models.AnyStops
	}
	rows = filterFlightResults(rows, opts)
	if opts.ReturnDate == "" {
		rows, _ = dropImplausible(rows, origin, destination, "")
		return rows
	}
	var same []models.FlightResult
	for i := range rows {
		if trip, days, ok := returnRow(&rows[i], currency); ok && days == away {
			sane, _ := dropImplausible(rows[i:i+1:i+1], origin, destination, trip.ReturnDate)
			same = append(same, sane...)
		}
	}
	return same
}

type nearbyDaysKey struct{}

// earlySavings is what a search starts for its savings pass before it has fares.
type earlySavings struct {
	began      time.Time
	nearbyDays func(context.Context) []models.FlightResult
}

// withNearbyDays starts NearbyDayFares when the search will look for savings,
// so the answer is there when the search is done and costs no time after it.
// The caller calls stop when the search has ended.
func withNearbyDays(ctx context.Context, client *batchexec.Client, origin, destination, date string, opts SearchOptions) (_ context.Context, stop func()) {
	if composeHackSaving == nil || flightSavingsOff(ctx, opts.NoHacks) {
		return ctx, func() {}
	}
	asking, stop := context.WithCancel(withoutLateFares(ctx)) // another day's fare is no answer
	done := make(chan struct{})
	var rows []models.FlightResult
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				slog.Warn("nearby days crashed", "panic", r)
			}
		}()
		rows = askNearbyDays(asking, client, origin, destination, date, opts)
	}()
	wait := func(ctx context.Context) []models.FlightResult {
		select {
		case <-done:
			return rows
		case <-ctx.Done():
			return nil
		}
	}
	return context.WithValue(ctx, nearbyDaysKey{}, earlySavings{time.Now(), wait}), stop
}
