package flights

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11544: a one-way date view asks Kiwi for weeks of days, then only for
// the days a week left out.

// kiwiWeeks is a stand-in Kiwi. answer gets each search's middle day, days
// either side and travellers, and returns the reply and an HTTP status.
type kiwiWeeks struct {
	mu     sync.Mutex
	asked  []string // "2027-02-11 +-3"
	trip   string   // the last "AMS,EIN-LIS back 15/02/2027 +-3"
	answer func(ctx context.Context, day time.Time, side, adults int) (string, int)
}

func (k *kiwiWeeks) RoundTrip(req *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(req.Body)
	var call struct {
		Params struct {
			Arguments struct {
				FlyFrom, FlyTo, DepartureDate string
				DepartureDateFlexDays, Adults int
				ReturnDate                    string
				ReturnDateFlexDays            int
				SelfTransfer                  *bool `json:"allow_self_transfer"`
			}
		}
	}
	_ = json.Unmarshal(raw, &call)
	payload, status := kiwiNone, http.StatusOK
	if a := call.Params.Arguments; a.DepartureDate != "" {
		day, err := time.Parse("02/01/2006", a.DepartureDate)
		if err != nil || a.FlyFrom != strings.ToUpper(a.FlyFrom) || a.FlyTo != strings.ToUpper(a.FlyTo) {
			return nil, fmt.Errorf("unexpected Kiwi search: %+v (%v)", a, err)
		}
		k.mu.Lock()
		k.asked = append(k.asked, fmt.Sprintf("%s +-%d", day.Format("2006-01-02"), a.DepartureDateFlexDays))
		k.trip = fmt.Sprintf("%s-%s back %s +-%d", a.FlyFrom, a.FlyTo, a.ReturnDate, a.ReturnDateFlexDays)
		if a.SelfTransfer != nil && !*a.SelfTransfer {
			k.trip += " on one ticket"
		}
		k.mu.Unlock()
		payload, status = k.answer(req.Context(), day, a.DepartureDateFlexDays, a.Adults)
	}
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	text, _ := json.Marshal(payload)
	body := `{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":` + string(text) + `}]}}`
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// kiwiFare is what the stand-in sells on a day; a day's cheapest is 100 + its
// day of the month, times the travellers.
func kiwiFare(day time.Time, clock string, price int) string {
	at := day.Format("2006-01-02") + "T" + clock
	return fmt.Sprintf(`{"id":"x","price":%d,"outbound":{"from":"AMS","to":"LIS","departureTime":%q,"arrivalTime":%q,"segments":[{"from":"AMS","to":"LIS","departureTime":%q,"arrivalTime":%q,"carrier":"TP","flightNumber":"1"}]}}`, price, at, at, at, at)
}

func kiwiReply(fares ...string) string {
	return fmt.Sprintf(`{"currency":"EUR","resultsCount":%d,"itineraries":[%s]}`, len(fares), strings.Join(fares, ","))
}

// allDays answers with every day asked for, except those in out when the
// search covers more than one day.
func allDays(out ...int) func(context.Context, time.Time, int, int) (string, int) {
	return func(_ context.Context, day time.Time, side, adults int) (string, int) {
		var fares []string
		for d := -side; d <= side; d++ {
			on := day.AddDate(0, 0, d)
			skip := false
			for _, o := range out {
				skip = skip || side > 0 && on.Day() == o
			}
			if !skip {
				price := (100 + on.Day()) * adults
				fares = append(fares, kiwiFare(on, "23:50:00", price), kiwiFare(on, "06:00:00", price+50))
			}
		}
		return kiwiReply(fares...), http.StatusOK
	}
}

// serveKiwiWeeks puts the stand-in where Kiwi was. Every other source counts
// as broken, so a real search asks Kiwi alone.
func serveKiwiWeeks(t *testing.T, answer func(context.Context, time.Time, int, int) (string, int)) *kiwiWeeks {
	t.Helper()
	k := &kiwiWeeks{answer: answer}
	client, limiter, wait, brk, refused := kiwiClient, kiwiLimiter, kiwiRetryPause, flightBreaker, kiwiRefused
	t.Cleanup(func() {
		kiwiClient, kiwiLimiter, kiwiRetryPause, flightBreaker, kiwiRefused = client, limiter, wait, brk, refused
	})
	kiwiClient, kiwiLimiter, kiwiRetryPause = &http.Client{Transport: k}, rate.NewLimiter(rate.Inf, 1), time.Millisecond
	flightBreaker, kiwiRefused = breaker.New(), &providerPause{}
	for _, other := range []string{"skiplagged", "ryanair", "wizzair", "transavia", "easyjet", "vueling", "norwegian"} {
		for range breaker.DefaultThreshold {
			flightBreaker.RecordFailure(other)
		}
	}
	return k
}

// noKiwiWeeks keeps Kiwi's weeks out of a test about something else.
func noKiwiWeeks(t *testing.T) {
	t.Helper()
	serveKiwiWeeks(t, func(context.Context, time.Time, int, int) (string, int) { return kiwiNone, http.StatusOK })
}

// kiwiDateView shows days from 2027-02-01. Each day asks Kiwi's own task only.
func kiwiDateView(t *testing.T, ctx context.Context, days int, opts DateSearchOptions, answer func(context.Context, time.Time, int, int) (string, int)) ([]string, *models.DateSearchResult) {
	t.Helper()
	k, search := serveKiwiWeeks(t, answer), searchDateFlights
	t.Cleanup(func() { searchDateFlights = search })
	searchDateFlights = func(ctx context.Context, c *batchexec.Client, from, to, day string, o SearchOptions) (*models.FlightSearchResult, error) {
		o.defaults()
		o.ReturnDate = "" // of a round trip, the way out
		out := runProviderTasks(ctx, []providerTask{kiwiTask(ctx, c, strings.ToUpper(from), strings.ToUpper(to), day, RankingCurrency(o), o)}, 1, perProviderTimeout)[0]
		return &models.FlightSearchResult{Success: len(out.flights) > 0, Count: len(out.flights), Flights: out.flights, ProviderStatuses: []models.ProviderStatus{out.status}}, nil
	}
	return k.view(t, ctx, days, opts)
}

func (k *kiwiWeeks) view(t *testing.T, ctx context.Context, days int, opts DateSearchOptions) ([]string, *models.DateSearchResult) {
	t.Helper()
	opts.FromDate = "2027-02-01"
	opts.ToDate = time.Date(2027, 2, days, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	view, err := SearchDates(ctx, "ams", "LIS", opts)
	if view == nil {
		t.Fatalf("no view: %v", err)
	}
	return k.asked, view
}

// The days' real searches find what the week stored: same currency, same
// options. A mismatch would ask Kiwi again for every day.
func TestDateViewDaysReadTheWeek(t *testing.T) {
	convert := flightCurrencyConverter
	t.Cleanup(func() { flightCurrencyConverter = convert })
	flightCurrencyConverter = func(_ context.Context, amount float64, _, to string) (float64, string) { return amount, to }
	for _, currency := range []string{"EUR", "USD"} {
		k := serveKiwiWeeks(t, allDays())
		asked, view := k.view(t, t.Context(), 7, DateSearchOptions{Adults: 2, Currency: currency})
		wantDaysIn(t, currency, view, 2, upTo(7)...)
		if want := []string{"2027-02-04 +-3"}; !sameSet(asked, want) {
			t.Errorf("currency %q: Kiwi asked %q, want %q", currency, asked, want)
		}
	}
}

func wantDays(t *testing.T, view *models.DateSearchResult, adults int, days ...int) {
	t.Helper()
	wantDaysIn(t, "EUR", view, adults, days...)
}

func wantDaysIn(t *testing.T, currency string, view *models.DateSearchResult, adults int, days ...int) {
	t.Helper()
	if len(view.Dates) != len(days) {
		t.Fatalf("%d days priced, want %d: %+v", len(view.Dates), len(days), view.Dates)
	}
	for i, d := range days {
		got, day := view.Dates[i], fmt.Sprintf("2027-02-%02d", d)
		if got.Date != day || got.Price != float64((100+d)*adults) || got.Currency != currency {
			t.Errorf("day %d: %s %.0f %s, want %s %d %s", i, got.Date, got.Price, got.Currency, day, (100+d)*adults, currency)
		}
	}
}

func upTo(n int) []int {
	days := make([]int, n)
	for i := range days {
		days[i] = i + 1
	}
	return days
}

func TestDateViewAsksKiwiForWeeks(t *testing.T) {
	for name, tc := range map[string]struct {
		days   int
		adults int
		out    []int // days a week leaves out
		asked  []string
	}{
		"a week in one search":                 {days: 7, adults: 1, asked: []string{"2027-02-04 +-3"}},
		"two travellers, prices not doubled":   {days: 7, adults: 2, asked: []string{"2027-02-04 +-3"}},
		"ten days in two searches":             {days: 10, adults: 1, asked: []string{"2027-02-04 +-3", "2027-02-09 +-1"}},
		"an even rest leaves one day over":     {days: 4, adults: 1, asked: []string{"2027-02-02 +-1", "2027-02-04 +-0"}},
		"one day is asked as it always was":    {days: 1, adults: 1, asked: []string{"2027-02-01 +-0"}},
		"days left out are asked on their own": {days: 7, adults: 1, out: []int{2, 5}, asked: []string{"2027-02-04 +-3", "2027-02-02 +-0", "2027-02-05 +-0"}},
	} {
		t.Run(name, func(t *testing.T) {
			asked, view := kiwiDateView(t, t.Context(), tc.days, DateSearchOptions{Adults: tc.adults}, allDays(tc.out...))
			wantDays(t, view, tc.adults, upTo(tc.days)...)
			if !sameSet(asked, tc.asked) {
				t.Errorf("Kiwi asked %q, want %q", asked, tc.asked)
			}
		})
	}
}

func sameSet(a, b []string) bool {
	count := map[string]int{}
	for _, s := range a {
		count[s]++
	}
	for _, s := range b {
		count[s]--
	}
	for _, n := range count {
		if n != 0 {
			return false
		}
	}
	return true
}

// A week that fails, or never answers, costs no day its own search.
func TestDateViewKiwiWeekWithoutAnswer(t *testing.T) {
	single := allDays()
	t.Run("fails", func(t *testing.T) {
		asked, view := kiwiDateView(t, t.Context(), 7, DateSearchOptions{}, func(ctx context.Context, day time.Time, side, adults int) (string, int) {
			if side > 0 {
				return kiwiFails, http.StatusOK
			}
			return single(ctx, day, side, adults)
		})
		wantDays(t, view, 1, upTo(7)...)
		if len(asked) != kiwiTries+7 {
			t.Errorf("Kiwi asked %d times, want %d", len(asked), kiwiTries+7)
		}
	})
	t.Run("never answers", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
		defer cancel()
		asked, view := kiwiDateView(t, ctx, 14, DateSearchOptions{}, func(ctx context.Context, day time.Time, side, adults int) (string, int) {
			if side > 0 {
				<-ctx.Done()
				return kiwiNone, http.StatusOK
			}
			return single(ctx, day, side, adults)
		})
		wantDays(t, view, 1, upTo(14)...)
		if len(asked) != 1+14 {
			t.Errorf("Kiwi asked %q, want one week and then 14 days", asked)
		}
	})
}

// A refusal in the second week keeps the first week's days, and no day is
// asked after it.
func TestDateViewKiwiRefusesSecondWeek(t *testing.T) {
	asked, view := kiwiDateView(t, t.Context(), 14, DateSearchOptions{}, func(ctx context.Context, day time.Time, side, adults int) (string, int) {
		if day.Day() > 7 {
			return kiwiNone, http.StatusTooManyRequests
		}
		return allDays()(ctx, day, side, adults)
	})
	wantDays(t, view, 1, upTo(7)...)
	if want := []string{"2027-02-04 +-3", "2027-02-11 +-3"}; !sameSet(asked, want) {
		t.Errorf("Kiwi asked %q, want %q", asked, want)
	}
	if strings.Count(view.Partial, "Kiwi") != 1 {
		t.Errorf("the refusal should be named once: %q", view.Partial)
	}
}

// A round-trip view asks Kiwi once for the week, by last day and nights, and
// then each day it left unpriced.
func TestRoundTripDateViewAsksTheWeekOnce(t *testing.T) {
	noCalendar(t)
	asked, _ := kiwiDateView(t, t.Context(), 7, DateSearchOptions{RoundTrip: true, Duration: 7}, allDays())
	want := []string{"2027-02-01 +-0"}
	for day := 1; day <= 7; day++ {
		want = append(want, fmt.Sprintf("2027-02-%02d +-0", day))
	}
	slices.Sort(asked)
	slices.Sort(want)
	if !slices.Equal(asked, want) {
		t.Errorf("Kiwi asked %q, want %q", asked, want)
	}
}
