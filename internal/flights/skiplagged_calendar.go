package flights

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/logredact"
	"github.com/MikkoParkkola/trvl/internal/models"
)

const (
	// skiplaggedCalendarDays is how many departure days one calendar request is
	// trusted for. An answer runs from 30 days before the asked day to 25 after.
	skiplaggedCalendarDays = 48
	// confirmedDays is how many of a range's cheapest calendar days are searched
	// again. The calendar misses some fares on separate tickets, and its prices
	// can be older than a search. A range this short needs no calendar at all.
	confirmedDays = 3
	// calendarNote replaces dateSweepNote when the calendar priced days.
	calendarNote = "Google Flights was not asked. Prices marked approximate come from Skiplagged's price calendar; only the cheapest were searched again there, so another day can have a cheaper fare on separate tickets."
)

// skiplaggedCalendar prices round trips of the given nights leaving on days
// from Skiplagged's price calendar, by departure day. A day the calendar does
// not name is absent: that says nothing about whether it has flights. A failed
// request leaves its days absent too, so the caller searches them one by one.
func skiplaggedCalendar(ctx context.Context, session, origin, destination string, days []time.Time, opts DateSearchOptions, nights int) map[string]models.DatePriceResult {
	priced := map[string]models.DatePriceResult{}
	currency := RankingCurrency(SearchOptions{Currency: opts.Currency})
	for len(days) > 0 {
		if _, stopped := stopsOf(ctx).stopped(nativeSkiplaggedID); stopped || ctx.Err() != nil {
			break // refused: no more calendars, and no single day either
		}
		block := days[:min(len(days), skiplaggedCalendarDays)]
		days = days[len(block):]
		middle := block[len(block)/2]
		raw, err := skiplaggedMCPCall(ctx, session, "sk_flex_departure_calendar", map[string]any{
			"origin":        origin,
			"destination":   destination,
			"departureDate": middle.Format(time.DateOnly),
			"returnDate":    middle.AddDate(0, 0, nights).Format(time.DateOnly),
			"currency":      currency,
			"adults":        opts.Adults,
		})
		var answer struct {
			Chart struct {
				Currency string `json:"currency"`
				Points   []struct {
					Departure string  `json:"departure"`
					Return    string  `json:"return"`
					Price     float64 `json:"price"`
				} `json:"points"`
			} `json:"chart"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &answer)
		}
		if err != nil {
			slog.Debug("skiplagged calendar failed", "error", logredact.Err(err))
			stopsOf(ctx).note(nativeSkiplaggedFailure(err))
			continue
		}
		if !strings.EqualFold(answer.Chart.Currency, currency) {
			continue
		}
		wanted := map[string]string{} // departure to return day
		for _, d := range block {
			wanted[d.Format(time.DateOnly)] = d.AddDate(0, 0, nights).Format(time.DateOnly)
		}
		for _, p := range answer.Chart.Points {
			if back, ok := wanted[p.Departure]; ok && back == p.Return && p.Price > 0 {
				priced[p.Departure] = models.DatePriceResult{
					Date: p.Departure, ReturnDate: p.Return, Price: p.Price, Currency: currency, Approximate: true,
				}
			}
		}
	}
	return priced
}

// calendarDaysToConfirm names the cheapest days still priced by the calendar
// alone, by nights away: confirmedDays of them over all stay lengths, because
// Skiplagged refuses after about a dozen requests. A tie goes to the earlier.
func calendarDaysToConfirm(prices returnPrices) map[int]map[string]bool {
	type stay struct {
		nights int
		models.DatePriceResult
	}
	var rows []stay
	for nights, byDay := range prices {
		for _, r := range byDay {
			if r.Approximate {
				rows = append(rows, stay{nights, r})
			}
		}
	}
	slices.SortFunc(rows, func(a, b stay) int {
		return cmp.Or(cmp.Compare(a.Price, b.Price), cmp.Compare(a.Date, b.Date), cmp.Compare(a.nights, b.nights))
	})
	confirm := map[int]map[string]bool{}
	for _, r := range rows[:min(len(rows), confirmedDays)] {
		if confirm[r.nights] == nil {
			confirm[r.nights] = map[string]bool{}
		}
		confirm[r.nights][r.Date] = true
	}
	return confirm
}

// calendarPriceStands reports whether a day keeps its calendar price after its
// own search, which is nil when the day was not searched. It goes when the
// search found a cheaper fare, or when Skiplagged itself answered: its search
// is newer than its calendar, also when it sells nothing that day any more.
func calendarPriceStands(calendar models.DatePriceResult, found *models.DatePriceResult, res *models.FlightSearchResult) bool {
	if found != nil && !strings.EqualFold(found.Currency, calendar.Currency) {
		return true // not comparable, and a range keeps one currency
	}
	if found != nil && found.Price <= calendar.Price {
		return false
	}
	if res != nil && calendar.Approximate {
		for _, st := range res.ProviderStatuses {
			if st.ID == nativeSkiplaggedID && st.Error == "" && dayStatusAsked(st.Status) {
				return false
			}
		}
	}
	return true
}
