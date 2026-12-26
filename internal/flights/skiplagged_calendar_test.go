package flights

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// calendarServer answers Skiplagged's price calendar with price(day) for every
// day of the 48 around the asked one, and counts the calendar requests.
func calendarServer(t *testing.T, price func(day string) float64) *[]map[string]any {
	t.Helper()
	var mu sync.Mutex
	asked := &[]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			Method string `json:"method"`
			Params struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&rpc)
		w.Header().Set("Mcp-Session-Id", "s")
		if rpc.Method == "initialize" {
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
			return
		}
		if rpc.Params.Name != "sk_flex_departure_calendar" {
			http.Error(w, "unexpected tool "+rpc.Params.Name, http.StatusBadRequest)
			return
		}
		mu.Lock()
		*asked = append(*asked, rpc.Params.Arguments)
		mu.Unlock()
		out, _ := time.Parse("2006-01-02", rpc.Params.Arguments["departureDate"].(string))
		back, _ := time.Parse("2006-01-02", rpc.Params.Arguments["returnDate"].(string))
		var points []string
		for d := out.AddDate(0, 0, -30); d.Before(out.AddDate(0, 0, 25)); d = d.AddDate(0, 0, 1) {
			day := d.Format("2006-01-02")
			if p := price(day); p > 0 {
				points = append(points, fmt.Sprintf(`{"departure":%q,"return":%q,"price":%g}`, day, d.Add(back.Sub(out)).Format("2006-01-02"), p))
			}
		}
		_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"chart":{"currency":%q,"points":[%s]}}}}`,
			rpc.Params.Arguments["currency"], strings.Join(points, ","))
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(skiplaggedSetEndpointForTest(srv.URL))
	return asked
}

// noCalendar leaves every day to its own search.
func noCalendar(t *testing.T) {
	t.Helper()
	calendarServer(t, func(string) float64 { return 0 })
}

// exactDays replaces the per-day search and records the days it was asked for.
func exactDays(t *testing.T, answer func(day string) (price float64, skiplagged models.ProviderStatus)) *sync.Map {
	t.Helper()
	noKiwiWeeks(t)
	asked, days, confirm := &sync.Map{}, searchDateFlights, confirmDateFlights
	t.Cleanup(func() { searchDateFlights, confirmDateFlights = days, confirm })
	searchDateFlights = func(_ context.Context, _ *batchexec.Client, _, _, day string, _ SearchOptions) (*models.FlightSearchResult, error) {
		asked.Store(day, true)
		price, st := answer(day)
		st.ID = nativeSkiplaggedID
		res := &models.FlightSearchResult{Success: true, ProviderStatuses: []models.ProviderStatus{st}}
		if price > 0 {
			res.Flights = []models.FlightResult{{Price: price, Currency: "EUR", FareType: models.FareSplitTickets}}
		}
		return res, nil
	}
	confirmDateFlights = searchDateFlights
	return asked
}

func daysAsked(m *sync.Map) (n int) {
	m.Range(func(_, _ any) bool { n++; return true })
	return n
}

var (
	skiplaggedFound   = models.ProviderStatus{Status: models.StatusOK, Results: 1}
	skiplaggedNothing = models.ProviderStatus{Status: models.StatusCheckedNoHit}
	skiplaggedRefused = models.ProviderStatus{Status: models.StatusRateLimited, Error: "skiplagged: rate limited"}
)

// marchPrice makes 5, 6 and 7 March the cheapest days.
func marchPrice(day string) float64 {
	switch day {
	case "2027-03-05":
		return 200
	case "2027-03-06":
		return 201
	case "2027-03-07":
		return 202
	}
	return 250
}

func searchMarch(t *testing.T, to string) (*models.DateSearchResult, map[string]models.DatePriceResult) {
	t.Helper()
	res, err := SearchDates(context.Background(), "AMS", "HEL", DateSearchOptions{
		FromDate: "2027-03-01", ToDate: to, RoundTrip: true, Duration: 4, Adults: 2, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]models.DatePriceResult{}
	for _, d := range res.Dates {
		by[d.Date] = d
	}
	return res, by
}

func TestReturnDays_CalendarPricesTheMonth(t *testing.T) {
	calendar := calendarServer(t, marchPrice)
	exact := exactDays(t, func(day string) (float64, models.ProviderStatus) {
		return map[string]float64{"2027-03-05": 180, "2027-03-06": 230, "2027-03-07": 202}[day], skiplaggedFound
	})
	res, by := searchMarch(t, "2027-03-31")
	if len(*calendar) != 1 || daysAsked(exact) != 3 || res.Count != 31 {
		t.Fatalf("calendar requests %d, exact searches %d, days %d; want 1, 3, 31", len(*calendar), daysAsked(exact), res.Count)
	}
	if a := (*calendar)[0]; a["adults"] != float64(2) || a["currency"] != "EUR" {
		t.Errorf("calendar asked with %v", a)
	}
	for day, want := range map[string]models.DatePriceResult{
		"2027-03-05": {Price: 180, ReturnDate: "2027-03-09", FareType: models.FareSplitTickets},
		"2027-03-06": {Price: 230, ReturnDate: "2027-03-10", FareType: models.FareSplitTickets}, // Skiplagged itself says dearer now
		"2027-03-20": {Price: 250, ReturnDate: "2027-03-24", Approximate: true},
	} {
		want.Date, want.Currency = day, "EUR"
		if by[day] != want {
			t.Errorf("%s = %+v, want %+v", day, by[day], want)
		}
	}
	if res.Partial != "" || res.Note != calendarNote {
		t.Errorf("partial %q, note %q", res.Partial, res.Note)
	}
}

func TestReturnDays_ConfirmingKeepsOrDropsTheCalendarPrice(t *testing.T) {
	calendarServer(t, marchPrice)
	exactDays(t, func(day string) (float64, models.ProviderStatus) {
		switch day {
		case "2027-03-05":
			return 226, skiplaggedRefused // only Kiwi answered, dearer
		case "2027-03-06":
			return 0, skiplaggedNothing // sold out
		}
		return 0, skiplaggedRefused
	})
	res, by := searchMarch(t, "2027-03-31")
	if d := by["2027-03-05"]; d.Price != 200 || !d.Approximate {
		t.Errorf("a refusal at Skiplagged must keep its calendar price, got %+v", d)
	}
	if d, ok := by["2027-03-06"]; ok {
		t.Errorf("a day Skiplagged no longer sells must go, got %+v", d)
	}
	if d := by["2027-03-07"]; d.Price != 202 || !d.Approximate {
		t.Errorf("got %+v", d)
	}
	if res.Count != 30 {
		t.Errorf("days = %d, want 30", res.Count)
	}
}

func TestReturnDays_AnotherCurrencyNeverReplacesTheCalendarPrice(t *testing.T) {
	cal := models.DatePriceResult{Price: 200, Currency: "EUR"}
	answered := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{{ID: nativeSkiplaggedID, Status: models.StatusOK}}}
	cal.Approximate = true
	if !calendarPriceStands(cal, &models.DatePriceResult{Price: 190, Currency: "USD"}, answered) {
		t.Error("a dollar fare replaced a euro fare")
	}
	if calendarPriceStands(cal, &models.DatePriceResult{Price: 210, Currency: "eur"}, answered) {
		t.Error("Skiplagged's own newer euro fare did not replace the calendar's")
	}
}

func TestReturnPrices_KiwiWeekBeatsTheCalendar(t *testing.T) {
	f := models.FlightResult{Price: 150, Currency: "EUR", FareType: models.FareRoundTrip, Legs: []models.FlightLeg{
		{Direction: "outbound", DepartureTime: "2027-03-09T10:00"}, {Direction: "inbound", DepartureTime: "2027-03-13T18:00"}}}
	row, nights, ok := returnRow(&f, "EUR")
	if !ok || nights != 4 || row.Date != "2027-03-09" || row.ReturnDate != "2027-03-13" || row.Approximate {
		t.Fatalf("row %+v, nights %d, ok %v", row, nights, ok)
	}
	prices := returnPrices{}
	prices.keepCheaper(4, models.DatePriceResult{Date: "2027-03-09", Price: 160, Currency: "EUR", Approximate: true})
	prices.keepCheaper(4, row)
	prices.keepCheaper(4, models.DatePriceResult{Date: "2027-03-09", Price: 170, Currency: "EUR", Approximate: true})
	if prices[4]["2027-03-09"] != row {
		t.Errorf("kept %+v", prices[4]["2027-03-09"])
	}
	// Skiplagged's own dearer answer does not remove Kiwi's fare.
	answered := &models.FlightSearchResult{ProviderStatuses: []models.ProviderStatus{{ID: nativeSkiplaggedID, Status: models.StatusOK}}}
	if !calendarPriceStands(row, nil, answered) {
		t.Error("Kiwi's fare was dropped")
	}
	args := buildKiwiSearchArgs("AMS", "HEL", "01/03/2027", "EUR", SearchOptions{Adults: 1, kiwiStays: &kiwiStays{lastDay: "07/03/2027", minNights: 3, maxNights: 5}})
	if args["departureDateTo"] != "07/03/2027" || args["nights_in_dst_from"] != 3 || args["nights_in_dst_to"] != 5 {
		t.Errorf("args %v", args)
	}
}

// Every stay length's calendar is read before the first single day: the days'
// own searches can use up what Skiplagged allows.
func TestReturnPrices_AllCalendarsBeforeAnyDay(t *testing.T) {
	calendar := calendarServer(t, marchPrice)
	exact := exactDays(t, func(string) (float64, models.ProviderStatus) { return 0, skiplaggedRefused })
	opts := DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-31", RoundTrip: true, Currency: "EUR"}
	ctx := WithReturnPrices(t.Context(), "AMS", "HEL", opts, []int{3, 4, 5})
	if len(*calendar) != 3 || daysAsked(exact) != 0 {
		t.Fatalf("%d calendars and %d days asked, want 3 and 0", len(*calendar), daysAsked(exact))
	}
	for _, nights := range []int{3, 4, 5} {
		opts.Duration = nights
		res, err := SearchDates(ctx, "AMS", "HEL", opts)
		if err != nil || len(res.Dates) != 31 {
			t.Fatalf("%d nights: %v, %+v", nights, err, res)
		}
	}
	// The three cheapest of all 93 prices are 5 March at each length.
	if _, ok := exact.Load("2027-03-05"); len(*calendar) != 3 || !ok || daysAsked(exact) != 1 {
		t.Errorf("%d calendars and %d days asked, want 3 and only 5 March", len(*calendar), daysAsked(exact))
	}
}

// A refused calendar is the last request Skiplagged gets, for any length.
func TestReturnPrices_ARefusedCalendarStopsSkiplagged(t *testing.T) {
	noKiwiWeeks(t)
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "sk_flex_departure_calendar") {
			asked.Add(1)
			http.Error(w, "slow down", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Mcp-Session-Id", "s")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(skiplaggedSetEndpointForTest(srv.URL))
	search := func(nights ...int) (context.Context, int32) {
		before := asked.Load()
		ctx := WithReturnPrices(t.Context(), "AMS", "HEL", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-31", Currency: "EUR"}, nights)
		return ctx, asked.Load() - before
	}
	_, one := search(3)
	ctx, three := search(3, 4, 5)
	if one == 0 || three != one {
		t.Errorf("%d calendar requests for three lengths, want the %d of one", three, one)
	}
	if _, stopped := stopsOf(ctx).stopped(nativeSkiplaggedID); !stopped {
		t.Error("the refusal is not remembered for the single days")
	}
}

// A day Skiplagged no longer sells is searched at the other sources too.
func TestConfirmReturnDay_SoldOutAsksTheOthers(t *testing.T) {
	native, days := nativeSkiplagged, searchDateFlights
	t.Cleanup(func() { nativeSkiplagged, searchDateFlights = native, days })
	var refused error
	nativeSkiplagged = func(context.Context, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true}, refused
	}
	others := 0
	searchDateFlights = func(context.Context, *batchexec.Client, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		others++
		return &models.FlightSearchResult{Success: true}, nil
	}
	for want, err := range []error{errors.New("skiplagged: down"), nil} {
		refused = err
		if _, err := confirmReturnDay(t.Context(), batchexec.SharedClient(), "AMS", "HEL", "2027-03-05", SearchOptions{ReturnDate: "2027-03-09", Currency: "EUR"}); err != nil || others != want {
			t.Errorf("Skiplagged says %v: the others asked %d times (%v), want %d", refused, others, err, want)
		}
	}
}

// A confirming search that finds only a dearer fare, or none, leaves Kiwi's.
func TestReturnDays_KiwiFareOutlivesACheaperCalendarPrice(t *testing.T) {
	for _, exact := range []float64{0, 240} {
		calendarServer(t, marchPrice)
		exactDays(t, func(string) (float64, models.ProviderStatus) { return exact, skiplaggedFound })
		day := func(price float64, approximate bool) returnPrices {
			return returnPrices{4: {"2027-03-05": {Date: "2027-03-05", ReturnDate: "2027-03-09", Price: price, Currency: "EUR", Approximate: approximate}}}
		}
		ctx := context.WithValue(t.Context(), returnFaresKey{}, returnFares{cheapest: day(200, true), kiwi: day(210, false)})
		res, err := SearchDates(ctx, "AMS", "HEL", DateSearchOptions{FromDate: "2027-03-05", ToDate: "2027-03-05", RoundTrip: true, Duration: 4, Currency: "EUR"})
		if err != nil || len(res.Dates) != 1 || res.Dates[0].Price != 210 {
			t.Errorf("exact %v: %v, %+v; want Kiwi's 210", exact, err, res)
		}
	}
}

func TestNativeRoundTrip_KeepsSeparateTickets(t *testing.T) {
	prev := nativeSkiplagged
	t.Cleanup(func() { nativeSkiplagged = prev })
	nativeSkiplagged = func(context.Context, string, string, string, SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{
			{Price: 185, Currency: "EUR", FareType: models.FareSplitTickets}, {Price: 90, Currency: "EUR"}}}, nil
	}
	rows, _ := searchNativeRoundTrip(context.Background(), DefaultClient(), "AMS", "HEL", "2027-03-04", "2027-03-07", SearchOptions{Adults: 1}, "EUR")
	if len(rows) != 1 || rows[0].FareType != models.FareSplitTickets {
		t.Errorf("rows = %+v, want the separate-ticket fare alone", rows)
	}
}

func TestReturnDays_DaysTheCalendarLeavesOutAreSearched(t *testing.T) {
	calendarServer(t, func(day string) float64 {
		if day == "2027-03-10" || day == "2027-03-11" {
			return 0
		}
		return marchPrice(day)
	})
	exact := exactDays(t, func(day string) (float64, models.ProviderStatus) {
		if day == "2027-03-11" {
			return 0, skiplaggedRefused
		}
		return 199, skiplaggedFound
	})
	res, by := searchMarch(t, "2027-03-31")
	if daysAsked(exact) != 5 || by["2027-03-10"].Price != 199 {
		t.Errorf("exact searches %d, 10 March %+v", daysAsked(exact), by["2027-03-10"])
	}
	if !strings.Contains(res.Partial, "2027-03-11") || strings.Contains(res.Partial, "2027-03-20") {
		t.Errorf("partial = %q, want 11 March only", res.Partial)
	}
}

func TestReturnDays_WithoutACalendarEveryDayIsSearched(t *testing.T) {
	noCalendar(t)
	exact := exactDays(t, func(string) (float64, models.ProviderStatus) { return 199, skiplaggedFound })
	res, _ := searchMarch(t, "2027-03-10")
	if daysAsked(exact) != 10 || res.Count != 10 || res.Note != dateSweepNote {
		t.Errorf("searches %d, days %d, note %q", daysAsked(exact), res.Count, res.Note)
	}
}

func TestReturnDays_CalendarRequests(t *testing.T) {
	calendar := calendarServer(t, marchPrice)
	exactDays(t, func(string) (float64, models.ProviderStatus) { return 199, skiplaggedFound })
	if res, _ := searchMarch(t, "2027-04-29"); len(*calendar) != 2 || res.Count != 60 { // 60 days, 48 a request
		t.Errorf("60 days: %d requests, %d days", len(*calendar), res.Count)
	}
	*calendar = nil
	searchMarch(t, "2027-03-03")
	if _, err := SearchDates(context.Background(), "AMS", "HEL", DateSearchOptions{FromDate: "2027-03-01", ToDate: "2027-03-05", Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	if len(*calendar) != 0 {
		t.Errorf("three days or one way need no calendar, asked %d times", len(*calendar))
	}
}

func TestSkiplagged_BusyIsTransient(t *testing.T) {
	_, err := parseSkiplaggedResponse([]byte(`{"jsonrpc":"2.0","id":2,"result":{"isError":true,"content":[{"type":"text","text":"Flight search is busy right now. Try again in 7 seconds."}]}}`))
	te, ok := err.(*skiplaggedTransientError)
	if !ok || te.after != 7*time.Second || !strings.Contains(te.Error(), "busy") {
		t.Errorf("err = %#v", err)
	}
}

func TestSkiplagged_SeparateTicketsAreNamed(t *testing.T) {
	const row = `{"airlines":"easyJet, Ryanair","layovers":1,"price":{"amount":184.88,"currency":"EUR"},"priceBasis":%q,"attributes":[%q],
		"departure":{"airport":"AMS","dateTime":"2027-03-04T15:15:00+01:00"},"arrival":{"airport":"HEL","dateTime":"2027-03-04T23:15:00+02:00"},
		"returnFlight":{"attributes":[%q],"departure":{"airport":"HEL","dateTime":"2027-03-07T21:10:00+02:00"},"arrival":{"airport":"AMS","dateTime":"2027-03-08T20:45:00+01:00"}}}`
	fl, err := parseSkiplaggedFlights(json.RawMessage(`{"flights":[` + strings.Join([]string{
		fmt.Sprintf(row, "separate_tickets", "standard", "virtual-interline"),
		fmt.Sprintf(row, "from", "standard", "standard"),
	}, ",") + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	if fl[0].FareType != models.FareSplitTickets || !fl[0].SelfConnect || !containsStr(fl[0].Warnings, skiplaggedSeparateTicketsWarning) {
		t.Errorf("separate tickets: %+v", fl[0])
	}
	if fl[1].FareType != models.FareRoundTrip || fl[1].SelfConnect {
		t.Errorf("one booking: %+v", fl[1])
	}
}
