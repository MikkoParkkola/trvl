package main

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/pricesignal"
	"github.com/MikkoParkkola/trvl/internal/watch"
)

var fvBase = time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)

func fvDay(n int) time.Time { return fvBase.AddDate(0, 0, n-1) }

// fvRoute returns 12 EUR points priced 100..210 (step 10) on days 1..12,
// stored newest-first so the view must sort them itself.
func fvRoute() []watch.PricePoint {
	var pts []watch.PricePoint
	for i := 12; i >= 1; i-- {
		pts = append(pts, watch.PricePoint{RouteKey: "FLIGHT|AMS|VLC|2027-01-15", Price: float64(90 + 10*i), Currency: "EUR", Timestamp: fvDay(i)})
	}
	return pts
}

func noWatchHistory(string) []watch.PricePoint { return nil }

func TestForecastView_RoutePointsHandComputed(t *testing.T) {
	v := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "EUR", "preference", fvRoute(), nil, noWatchHistory)
	if v.Reason != "ok" {
		t.Fatalf("reason = %q, want ok", v.Reason)
	}
	p := v.Position
	if p == nil || p.Observations != 12 || p.Low != 100 || p.High != 210 || p.Median != 155 {
		t.Fatalf("position = %+v, want 12 obs, low 100, high 210, median 155", p)
	}
	// (150-155)/155*100
	if math.Abs(p.VsMedianPct-(-3.2258)) > 0.001 {
		t.Fatalf("vs median = %v, want -3.2258", p.VsMedianPct)
	}
	// Terciles of 100..210 are 136.67 and 173.33, so 150 is typical.
	if p.Band != pricesignal.BandTypical || p.Verdict != pricesignal.VerdictNeutral {
		t.Fatalf("band/verdict = %s/%s, want typical/neutral", p.Band, p.Verdict)
	}
	if v.FirstSeen == nil || !v.FirstSeen.Equal(fvDay(1)) || v.LastSeen == nil || !v.LastSeen.Equal(fvDay(12)) {
		t.Fatalf("first/last = %v/%v, want day 1/day 12", v.FirstSeen, v.LastSeen)
	}
	if v.Currency != "EUR" || v.CurrencySource != "preference" {
		t.Fatalf("currency = %q (%s)", v.Currency, v.CurrencySource)
	}
	low := buildForecastView("flight", "AMS-VLC", "2027-01-15", 120, "EUR", "flag", fvRoute(), nil, noWatchHistory)
	if low.Position.Band != pricesignal.BandLow || low.Position.Verdict != pricesignal.VerdictBuy {
		t.Fatalf("quote 120 band/verdict = %s/%s, want low/buy", low.Position.Band, low.Position.Verdict)
	}
}

func TestForecastView_MergesOnlyTheBestOneWayWatch(t *testing.T) {
	watches := []watch.Watch{
		{ID: "best", Type: "flight", Origin: "ams", Destination: "vlc", DepartDate: "2027-01-15", Currency: "EUR"},
		{ID: "thin", Type: "flight", Origin: "AMS", Destination: "VLC", DepartDate: "2027-01-15", Currency: "EUR"},
		{ID: "roundtrip", Type: "flight", Origin: "AMS", Destination: "VLC", DepartDate: "2027-01-15", ReturnDate: "2027-01-20", Currency: "EUR"},
		{ID: "otherdate", Type: "flight", Origin: "AMS", Destination: "VLC", DepartDate: "2027-01-16", Currency: "EUR"},
	}
	hist := map[string][]watch.PricePoint{
		"best": {
			{WatchID: "best", Price: 97, Currency: "EUR", Timestamp: fvDay(14)},
			{WatchID: "best", Price: 95, Currency: "EUR", Timestamp: fvDay(13)},
			{WatchID: "best", Price: 96, Currency: "EUR", Timestamp: fvDay(15)},
		},
		"thin":      {{WatchID: "thin", Price: 1, Currency: "EUR", Timestamp: fvDay(16)}},
		"roundtrip": {{WatchID: "roundtrip", Price: 50, Currency: "EUR", Timestamp: fvDay(2)}, {WatchID: "roundtrip", Price: 51, Currency: "EUR", Timestamp: fvDay(3)}, {WatchID: "roundtrip", Price: 52, Currency: "EUR", Timestamp: fvDay(4)}, {WatchID: "roundtrip", Price: 53, Currency: "EUR", Timestamp: fvDay(5)}},
		"otherdate": {{WatchID: "otherdate", Price: 2, Currency: "EUR", Timestamp: fvDay(2)}, {WatchID: "otherdate", Price: 3, Currency: "EUR", Timestamp: fvDay(3)}, {WatchID: "otherdate", Price: 4, Currency: "EUR", Timestamp: fvDay(4)}, {WatchID: "otherdate", Price: 5, Currency: "EUR", Timestamp: fvDay(5)}},
	}
	route := append(fvRoute(),
		watch.PricePoint{Price: 10, Currency: "USD", Timestamp: fvDay(20)},
		watch.PricePoint{Price: 0, Currency: "EUR", Timestamp: fvDay(21)},
		watch.PricePoint{Price: math.NaN(), Currency: "EUR", Timestamp: fvDay(22)},
		watch.PricePoint{Price: math.Inf(1), Currency: "EUR", Timestamp: fvDay(23)},
		watch.PricePoint{Price: 20, Currency: "", Timestamp: fvDay(24)},
	)
	v := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "EUR", "flag", route, watches, func(id string) []watch.PricePoint { return hist[id] })
	if v.Position == nil || v.Position.Observations != 15 || v.Position.Low != 95 || v.Position.High != 210 {
		t.Fatalf("position = %+v, want 15 obs (12 route + 3 best watch), low 95, high 210", v.Position)
	}
	if v.LastSeen == nil || !v.LastSeen.Equal(fvDay(15)) {
		t.Fatalf("last seen = %v, want day 15", v.LastSeen)
	}
	if v.DroppedOtherCurrency != 1 {
		t.Fatalf("dropped other currency = %d, want 1 (the USD route point)", v.DroppedOtherCurrency)
	}
}

func TestForecastView_WatchChosenByQuoteCurrencyThenID(t *testing.T) {
	one := func(id string, price float64, cur string, n int) []watch.PricePoint {
		var s []watch.PricePoint
		for i := 0; i < n; i++ {
			s = append(s, watch.PricePoint{WatchID: id, Price: price, Currency: cur, Timestamp: fvDay(20 + i)})
		}
		return s
	}
	w := func(id string) watch.Watch {
		return watch.Watch{ID: id, Type: "flight", Origin: "AMS", Destination: "VLC", DepartDate: "2027-01-15"}
	}
	hist := map[string][]watch.PricePoint{
		"aa": one("aa", 300, "USD", 5), // longest, wrong currency
		"zz": one("zz", 90, "EUR", 2),
	}
	get := func(id string) []watch.PricePoint { return hist[id] }
	v := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "EUR", "flag", fvRoute(), []watch.Watch{w("aa"), w("zz")}, get)
	if v.Position.Observations != 14 || v.Position.Low != 90 {
		t.Fatalf("obs/low = %d/%v, want 14/90 from the EUR watch", v.Position.Observations, v.Position.Low)
	}
	none := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "GBP", "flag", nil, []watch.Watch{w("aa"), w("zz")}, get)
	if none.Reason != "no_history_in_currency" || strings.Join(none.CurrenciesWithHistory, ",") != "EUR,USD" || none.DroppedOtherCurrency != 7 {
		t.Fatalf("GBP view = %q %v dropped %d, want no_history_in_currency [EUR USD] dropped 7", none.Reason, none.CurrenciesWithHistory, none.DroppedOtherCurrency)
	}

	hist = map[string][]watch.PricePoint{"b": one("b", 80, "EUR", 3), "a": one("a", 70, "EUR", 3)}
	for _, order := range [][]watch.Watch{{w("b"), w("a")}, {w("a"), w("b")}} {
		tie := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "EUR", "flag", nil, order, get)
		if tie.Position.Low != 70 || tie.Position.Observations != 3 {
			t.Fatalf("tie order %s,%s: low %v obs %d, want watch a (70, 3)", order[0].ID, order[1].ID, tie.Position.Low, tie.Position.Observations)
		}
	}
}

func TestForecastView_HotelIgnoresWatches(t *testing.T) {
	route := []watch.PricePoint{}
	for i := 1; i <= 10; i++ {
		route = append(route, watch.PricePoint{Price: float64(100 + i), Currency: "EUR", Timestamp: fvDay(i)})
	}
	watches := []watch.Watch{{ID: "h", Type: "hotel", Origin: "h123", DepartDate: "2027-01-15", Currency: "EUR"}}
	v := buildForecastView("hotel", "h123", "2027-01-15", 105, "EUR", "flag", route, watches, func(string) []watch.PricePoint {
		return []watch.PricePoint{{Price: 1, Currency: "EUR", Timestamp: fvDay(30)}}
	})
	if v.Reason != "ok" || v.Position.Observations != 10 || v.Position.Low != 101 {
		t.Fatalf("hotel view = %+v / %+v, want 10 route obs, low 101", v, v.Position)
	}
}

func TestForecastView_CurrencyReasons(t *testing.T) {
	var usd []watch.PricePoint
	for i := 1; i <= 3; i++ {
		usd = append(usd, watch.PricePoint{Price: float64(200 + i), Currency: "USD", Timestamp: fvDay(i)})
	}
	v := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "EUR", "preference", usd, nil, noWatchHistory)
	if v.Reason != "no_history_in_currency" || v.Position != nil || v.FirstSeen != nil || v.LastSeen != nil {
		t.Fatalf("EUR over USD history = %+v, want no_history_in_currency with nil position/times", v)
	}
	if strings.Join(v.CurrenciesWithHistory, ",") != "USD" {
		t.Fatalf("currencies with history = %v, want [USD]", v.CurrenciesWithHistory)
	}
	lower := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "usd", "flag", usd, nil, noWatchHistory)
	if lower.Currency != "USD" || lower.Position == nil || lower.Position.Observations != 3 || lower.Reason != "not_confident" {
		t.Fatalf("lowercase usd = %+v, want USD, 3 obs, not_confident", lower)
	}
	empty := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "EUR", "preference", nil, nil, noWatchHistory)
	if empty.Reason != "no_history" || empty.Position != nil || len(empty.CurrenciesWithHistory) != 0 {
		t.Fatalf("empty = %+v, want no_history", empty)
	}
}

func TestForecastView_ConfidenceFloorBoundary(t *testing.T) {
	pts := fvRoute()[:9]
	if v := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "EUR", "flag", pts, nil, noWatchHistory); v.Reason != "not_confident" || v.Position.Band != pricesignal.BandUnknown {
		t.Fatalf("9 points = %q/%s, want not_confident/unknown", v.Reason, v.Position.Band)
	}
	if v := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "EUR", "flag", fvRoute()[:10], nil, noWatchHistory); v.Reason != "ok" {
		t.Fatalf("10 points = %q, want ok", v.Reason)
	}
}
