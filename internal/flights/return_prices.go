package flights

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// returnPrices are a range's round-trip fares by nights away and departure day,
// read many days at a time before any day is searched on its own.
type returnPrices map[int]map[string]models.DatePriceResult

// returnFares is what a range's calendars and weeks said. kiwi repeats Kiwi's
// own fares: one stays the answer when a cheaper calendar price proves wrong.
type returnFares struct{ cheapest, kiwi returnPrices }

type returnFaresKey struct{}

// kiwiStays widens one Kiwi search to every departure up to lastDay (day/month/
// year) and every stay of minNights to maxNights.
type kiwiStays struct {
	lastDay              string
	minNights, maxNights int
}

// kiwiWeeksRoom bounds the wait for Kiwi's weeks: it often fails a search at
// random, and Skiplagged's calendar already covers the days.
const kiwiWeeksRoom = 25 * time.Second

// WithReturnPrices reads the round-trip fares of every stay length in nights
// for the whole range: a price calendar per length from Skiplagged and a search
// per week from Kiwi. It runs before the first day's own search, because those
// can use up what the sources allow. SearchDates reads the result from ctx.
func WithReturnPrices(ctx context.Context, origin, destination string, opts DateSearchOptions, nights []int) context.Context {
	opts.defaults()
	from, errFrom := models.ParseDate(opts.FromDate)
	to, errTo := models.ParseDate(opts.ToDate)
	if errFrom != nil || errTo != nil || len(nights) == 0 {
		return ctx // SearchDates says what is wrong
	}
	var days []time.Time
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		days = append(days, d)
	}
	fares := returnFares{cheapest: returnPrices{}}
	if len(days) > confirmedDays {
		ctx = withDateSweep(ctx) // one stop list for every stay length
		weeks := make(chan returnPrices, 1)
		go func() { weeks <- kiwiReturnWeeks(ctx, origin, destination, days, opts, nights) }()
		if session, err := skiplaggedInitSession(ctx); err != nil {
			slog.Debug("skiplagged calendar: no session", "error", logredact.Err(err))
		} else {
			for _, n := range nights {
				for _, row := range skiplaggedCalendar(ctx, session, origin, destination, days, opts, n) {
					fares.cheapest.keepCheaper(n, row)
				}
			}
		}
		fares.kiwi = <-weeks
		for n, byDay := range fares.kiwi {
			for _, row := range byDay {
				fares.cheapest.keepCheaper(n, row)
			}
		}
	}
	return context.WithValue(ctx, returnFaresKey{}, fares)
}

// keepCheaper stores row unless the day has a cheaper one.
func (p returnPrices) keepCheaper(nights int, row models.DatePriceResult) {
	if p[nights] == nil {
		p[nights] = map[string]models.DatePriceResult{}
	}
	if have, ok := p[nights][row.Date]; !ok || row.Price <= have.Price {
		p[nights][row.Date] = row
	}
}

// kiwiReturnWeeks asks Kiwi once per week of departures for all stay lengths.
// Each answer names its cheapest trips only, so many days stay absent.
func kiwiReturnWeeks(ctx context.Context, origin, destination string, days []time.Time, opts DateSearchOptions, nights []int) returnPrices {
	ctx, cancel := context.WithTimeout(ctx, kiwiWeeksRoom)
	defer cancel()
	currency := RankingCurrency(SearchOptions{Currency: opts.Currency})
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		found = returnPrices{}
		slots = make(chan struct{}, maxConcurrentDateSearches)
	)
	for week := range slices.Chunk(days, 7) {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() != nil || flightBreaker.Tripped("kiwi") {
				return
			}
			first := week[0].Format(time.DateOnly)
			rows, err := SearchKiwiFlights(ctx, strings.ToUpper(origin), strings.ToUpper(destination), first, currency, SearchOptions{
				Adults: opts.Adults, SortBy: models.SortCheapest,
				kiwiStays: &kiwiStays{lastDay: week[len(week)-1].Format("02/01/2006"), minNights: slices.Min(nights), maxNights: slices.Max(nights)},
			})
			if err != nil {
				slog.Debug("kiwi: week of return trips not answered", "first", first, "error", logredact.Err(err))
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for i := range rows {
				if row, stay, ok := returnRow(&rows[i], currency); ok && slices.Contains(nights, stay) {
					found.keepCheaper(stay, row)
				}
			}
		})
	}
	wg.Wait()
	return found
}

// returnRow reads a round-trip fare's days from its legs. The stay runs from
// the first outbound to the first inbound departure.
func returnRow(f *models.FlightResult, currency string) (row models.DatePriceResult, nights int, ok bool) {
	first := map[string]string{}
	for _, l := range f.Legs {
		if len(l.DepartureTime) >= len(time.DateOnly) && first[l.Direction] == "" {
			first[l.Direction] = l.DepartureTime[:len(time.DateOnly)]
		}
	}
	out, errOut := time.Parse(time.DateOnly, first["outbound"])
	back, errBack := time.Parse(time.DateOnly, first["inbound"])
	if errOut != nil || errBack != nil || f.Price <= 0 || !strings.EqualFold(f.Currency, currency) {
		return row, 0, false
	}
	row = models.DatePriceResult{Date: first["outbound"], ReturnDate: first["inbound"], Price: f.Price, Currency: currency}
	row.FareType, row.Warning = dateFareKind(f)
	row.Airline, row.AirlineCode = f.Legs[0].Airline, f.Legs[0].AirlineCode
	return row, int(back.Sub(out).Hours() / 24), true
}

// confirmReturnDay searches one calendar day at Skiplagged itself. Kiwi was
// asked by the week, and is asked for the day when Skiplagged sells nothing.
func confirmReturnDay(ctx context.Context, client *batchexec.Client, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	if _, stopped := stopsOf(ctx).stopped(nativeSkiplaggedID); stopped {
		return &models.FlightSearchResult{}, nil
	}
	rows, statuses := searchNativeRoundTrip(ctx, client, origin, destination, date, opts.ReturnDate, opts, RankingCurrency(opts))
	if len(rows) == 0 && len(statuses) > 0 && statuses[0].Error == "" {
		return searchDateFlights(ctx, client, origin, destination, date, opts)
	}
	return &models.FlightSearchResult{Success: true, Count: len(rows), Flights: rows, ProviderStatuses: statuses}, nil
}
