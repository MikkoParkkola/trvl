package flights

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Kiwi answers "this day, give or take three" in one request. A one-way date
// view asks it for whole weeks first, then only for the days a week left out
// (MIK-11544). A week never makes a day empty: a day it does not name is asked
// on its own.

// kiwiWindowRoom caps the time all weeks together may take, so the days still
// get theirs when Kiwi does not answer.
const kiwiWindowRoom = 15 * time.Second

type kiwiWindowKey struct{}

// kiwiWindow holds each day's flights by the request that would ask for it.
// It is filled before the days start and only read after that.
type kiwiWindow map[string][]models.FlightResult

func kiwiDayKey(origin, destination, day, currency string, opts SearchOptions) string {
	return fmt.Sprint(buildKiwiSearchArgs(strings.ToUpper(origin), strings.ToUpper(destination), day, currency, opts))
}

// kiwiStored returns what the sweep's weeks already hold for this day.
func kiwiStored(ctx context.Context, origin, destination, day, currency string, opts SearchOptions) []models.FlightResult {
	w, _ := ctx.Value(kiwiWindowKey{}).(kiwiWindow)
	if w == nil {
		return nil
	}
	return w[kiwiDayKey(origin, destination, day, currency, opts)]
}

// kiwiTask is a day's Kiwi search. A stored day sends nothing, so neither the
// sweep's stop list nor the breaker applies to it.
func kiwiTask(ctx context.Context, client *batchexec.Client, origin, destination, day, currency string, opts SearchOptions) providerTask {
	eligible := kiwiSearchEligible(client, opts)
	if stored := kiwiStored(ctx, origin, destination, day, currency, opts); eligible && len(stored) > 0 {
		return providerTask{name: "kiwi", local: true, run: func(context.Context) providerOutcome {
			return kiwiFound(stored)
		}}
	}
	return providerTask{name: "kiwi", local: !eligible, run: func(ctx context.Context) providerOutcome {
		return runKiwiProvider(ctx, client, origin, destination, day, currency, opts)
	}}
}

// withKiwiWindow asks Kiwi for the days in blocks of up to seven and returns a
// context that carries the answers. Fewer than three days are not worth a block.
func withKiwiWindow(ctx context.Context, origin, destination string, days []time.Time, opts SearchOptions) context.Context {
	if len(days) < 3 {
		return ctx
	}
	room := kiwiWindowRoom
	if end, ok := ctx.Deadline(); ok {
		room = min(room, time.Until(end)/3)
	}
	asking, cancel := context.WithTimeout(ctx, room)
	defer cancel()

	// What a day's own search uses: a sweep has no Google fare to take it from.
	currency := flightSearchCurrency(nil)
	stops := stopsOf(ctx)
	stored := kiwiWindow{}
	for len(days) >= 3 && asking.Err() == nil {
		if _, stopped := stops.stopped("kiwi"); stopped || flightBreaker.Tripped("kiwi") {
			break
		}
		// Days either side of the middle one, never a day outside the view.
		side := min(3, (len(days)-1)/2)
		block := opts
		block.DepartureFlexDays = side
		middle := days[side].Format("2006-01-02")
		found, err := SearchKiwiFlights(asking, strings.ToUpper(origin), strings.ToUpper(destination), middle, currency, block)
		if err != nil {
			slog.Debug("kiwi: week not answered, its days are asked one by one", "middle", middle, "error", logredact.Err(err))
			stops.note(kiwiFailed(err).status)
		}
		for _, f := range found {
			if len(f.Legs) == 0 || len(f.Legs[0].DepartureTime) < len("2006-01-02") {
				continue
			}
			key := kiwiDayKey(origin, destination, f.Legs[0].DepartureTime[:len("2006-01-02")], currency, opts)
			stored[key] = append(stored[key], f)
		}
		days = days[2*side+1:]
	}
	return context.WithValue(ctx, kiwiWindowKey{}, stored)
}
