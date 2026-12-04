package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/MikkoParkkola/trvl/internal/forecast"
	"github.com/MikkoParkkola/trvl/internal/watch"
)

// runForecastCLI runs a standalone forecast command with the root's --format
// flag attached, returning stdout and stderr separately.
func runForecastCLI(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	cmd := forecastCmd()
	cmd.Flags().String("format", "table", "")
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), errOut.String(), err
}

func seedForecastStore(t *testing.T, date string) {
	t.Helper()
	home := t.TempDir()
	setTestHome(t, home)
	store := watch.NewStore(filepath.Join(home, ".trvl"))
	if err := store.Load(); err != nil {
		t.Fatalf("load store: %v", err)
	}
	key := watch.RouteKey("flight", "AMS", "VLC", date)
	for i := 0; i < 12; i++ {
		if err := store.RecordObservation(key, float64(100+10*i), "EUR"); err != nil {
			t.Fatalf("record: %v", err)
		}
	}
}

type forecastJSON struct {
	Reason         string `json:"reason"`
	Currency       string `json:"currency"`
	CurrencySource string `json:"currency_source"`
	Position       *struct {
		Observations int     `json:"observations"`
		Median       float64 `json:"median"`
		Band         string  `json:"band"`
	} `json:"position"`
	FirstSeen *time.Time `json:"first_seen"`
}

func TestForecastCLI_ReadsWatchStore(t *testing.T) {
	date := time.Now().UTC().AddDate(0, 2, 0).Format("2006-01-02")
	seedForecastStore(t, date)
	stdout, _, err := runForecastCLI(t, "AMS-VLC", "--trip-date", date, "--price", "150", "--format", "json")
	if err != nil {
		t.Fatalf("forecast: %v", err)
	}
	var got forecastJSON
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("decode %q: %v", stdout, err)
	}
	if got.Reason != "ok" || got.Position == nil || got.Position.Observations != 12 || got.Position.Median != 155 {
		t.Fatalf("json = %s, want ok with 12 observations, median 155", stdout)
	}
	if got.Currency != "EUR" || got.CurrencySource != "preference" || got.FirstSeen == nil {
		t.Fatalf("json = %s, want EUR from preference and first_seen set", stdout)
	}
	for _, gone := range []string{`"season"`, `"forecast"`, `"samples"`} {
		if strings.Contains(stdout, gone) {
			t.Fatalf("removed key %s still in JSON: %s", gone, stdout)
		}
	}

	table, _, err := runForecastCLI(t, "AMS-VLC", "--trip-date", date, "--price", "150")
	if err != nil {
		t.Fatalf("forecast table: %v", err)
	}
	for _, want := range []string{"AMS-VLC", "150.00 EUR", "12 prices", "typical"} {
		if !strings.Contains(table, want) {
			t.Fatalf("table missing %q:\n%s", want, table)
		}
	}
}

func TestForecastCLI_DeprecatedFlagsStillParse(t *testing.T) {
	date := time.Now().UTC().AddDate(0, 2, 0).Format("2006-01-02")
	seedForecastStore(t, date)
	plain, _, err := runForecastCLI(t, "AMS-VLC", "--trip-date", date, "--price", "150", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range [][]string{{"--horizon", "7"}, {"--history-path", "/nonexistent/deal-history.json"}} {
		args := append([]string{"AMS-VLC", "--trip-date", date, "--price", "150", "--format", "json"}, extra...)
		stdout, stderr, err := runForecastCLI(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", extra, err)
		}
		// cobra writes the deprecation notice via OutOrStderr, which a test that
		// captures stdout redirects there; a real run sends it to stderr.
		notice := stdout + stderr
		if !strings.Contains(notice, "deprecated") {
			t.Fatalf("%v: no deprecation notice: %q", extra, notice)
		}
		if lastLine(stdout) != lastLine(plain) {
			t.Fatalf("%v changed output:\n%s\nvs\n%s", extra, stdout, plain)
		}
	}
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

func TestForecastCLI_ValidationErrors(t *testing.T) {
	setTestHome(t, t.TempDir())
	future := time.Now().UTC().AddDate(0, 2, 0).Format("2006-01-02")
	past := time.Now().UTC().AddDate(0, 0, -2).Format("2006-01-02")
	cases := map[string][]string{
		"missing trip date": {"AMS-VLC", "--price", "150"},
		"past trip date":    {"AMS-VLC", "--trip-date", past, "--price", "150"},
		"zero price":        {"AMS-VLC", "--trip-date", future, "--price", "0"},
		"negative price":    {"AMS-VLC", "--trip-date", future, "--price", "-5"},
		"NaN price":         {"AMS-VLC", "--trip-date", future, "--price", "NaN"},
		"Inf price":         {"AMS-VLC", "--trip-date", future, "--price", "Inf"},
		"bad route":         {"AMSVLC", "--trip-date", future, "--price", "150"},
		"invalid kind":      {"AMS-VLC", "--kind", "car", "--trip-date", future, "--price", "150"},
		"invalid currency":  {"AMS-VLC", "--trip-date", future, "--price", "150", "--currency", "EURO"},
	}
	for name, args := range cases {
		if _, _, err := runForecastCLI(t, args...); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	today := time.Now().UTC().Format("2006-01-02")
	if _, _, err := runForecastCLI(t, "AMS-VLC", "--trip-date", today, "--price", "150"); err != nil {
		t.Errorf("today's trip date refused: %v", err)
	}
}

func TestRenderForecastView_NonOKReasons(t *testing.T) {
	var b bytes.Buffer
	renderForecastView(&b, forecastView{Route: "AMS-VLC", Kind: "flight", Date: "2027-01-15", Price: 150, Currency: "EUR", CurrencySource: "preference", Reason: "no_history"})
	if out := b.String(); !strings.Contains(out, "No prices recorded for this trip") || !strings.Contains(out, "display currency") {
		t.Fatalf("no_history table = %q", out)
	}
	b.Reset()
	renderForecastView(&b, forecastView{Route: "AMS-VLC", Price: 150, Currency: "EUR", CurrencySource: "flag", Reason: "no_history_in_currency", CurrenciesWithHistory: []string{"NOK", "USD"}})
	if out := b.String(); !strings.Contains(out, "History exists in NOK, USD") || strings.Contains(out, "display currency") {
		t.Fatalf("no_history_in_currency table = %q", out)
	}
	b.Reset()
	v := buildForecastView("flight", "AMS-VLC", "2027-01-15", 150, "EUR", "flag", fvRoute()[:9], nil, noWatchHistory)
	renderForecastView(&b, v)
	if out := b.String(); !strings.Contains(out, "not enough history yet (9 of 10 prices)") {
		t.Fatalf("not_confident table = %q", out)
	}
}

func TestRenderSparkline_MarkerMatchesHistogramBucket(t *testing.T) {
	// With three buckets over 0.01..0.04, (q-min)/(max-min)*n puts 0.03 in
	// bucket 2 while the histogram's (q-min)/width puts it in bucket 1.
	samples := []float64{0.01, 0.03, 0.04}
	for _, quote := range samples {
		c := forecast.HistogramOf(samples, 3, quote)
		with := forecast.HistogramOf(append(append([]float64{}, samples...), quote), 3, quote)
		want := -1
		for i := range c.Buckets {
			if with.Buckets[i] != c.Buckets[i] {
				want = i
			}
		}
		s := renderSparkline(c)
		idx := strings.IndexRune(s, '▏')
		if idx < 0 || utf8.RuneCountInString(s[:idx]) != want {
			t.Fatalf("quote %v: sparkline %q, histogram put it in bucket %d", quote, s, want)
		}
	}
}

func writeForecastPrefs(t *testing.T, currency string) {
	t.Helper()
	home, _ := os.UserHomeDir()
	if err := os.MkdirAll(filepath.Join(home, ".trvl"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".trvl", "preferences.json"), []byte(`{"display_currency":"`+currency+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestForecastCLI_CurrencyHotelAndEmptyPaths(t *testing.T) {
	date := time.Now().UTC().AddDate(0, 2, 0).Format("2006-01-02")
	seedForecastStore(t, date) // 12 EUR flight prices
	home, _ := os.UserHomeDir()
	store := watch.NewStore(filepath.Join(home, ".trvl"))
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	hotelKey := watch.RouteKey("hotel", "h123", "", date)
	for i := 0; i < 3; i++ {
		if err := store.RecordObservation(hotelKey, float64(80+10*i), "NOK"); err != nil {
			t.Fatal(err)
		}
	}
	decode := func(args ...string) forecastJSON {
		t.Helper()
		stdout, _, err := runForecastCLI(t, append(args, "--format", "json")...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		var got forecastJSON
		if err := json.Unmarshal([]byte(stdout), &got); err != nil {
			t.Fatalf("decode %q: %v", stdout, err)
		}
		return got
	}

	writeForecastPrefs(t, "NOK")
	hotel := decode("h123", "--kind", "hotel", "--trip-date", date, "--price", "90")
	if hotel.Currency != "NOK" || hotel.CurrencySource != "preference" || hotel.Position == nil || hotel.Position.Observations != 3 {
		t.Fatalf("hotel via NOK preference = %+v", hotel)
	}
	flightNOK := decode("AMS-VLC", "--trip-date", date, "--price", "150")
	if flightNOK.Reason != "no_history_in_currency" || flightNOK.Position != nil || flightNOK.FirstSeen != nil {
		t.Fatalf("flight in NOK = %+v, want no_history_in_currency with null position", flightNOK)
	}
	flag := decode("AMS-VLC", "--trip-date", date, "--price", "150", "--currency", "eur")
	if flag.Currency != "EUR" || flag.CurrencySource != "flag" || flag.Position == nil || flag.Position.Observations != 12 {
		t.Fatalf("--currency eur = %+v", flag)
	}
	stdout, _, err := runForecastCLI(t, "HEL-RIX", "--trip-date", date, "--price", "50", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"reason":"no_history"`, `"position":null`, `"first_seen":null`, `"last_seen":null`, `"curve":null`} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("empty history JSON missing %s: %s", want, stdout)
		}
	}
	if _, _, err := runForecastCLI(t, "AMS-VLC", "--trip-date", "15/01/2027", "--price", "150"); err == nil || !strings.Contains(err.Error(), "invalid trip-date") {
		t.Fatalf("malformed date error = %v", err)
	}
}

func TestRenderSparkline_ValidUTF8AndMarkerEdges(t *testing.T) {
	c := forecast.Curve{Buckets: []int{1, 3, 2}, Min: 80, Max: 160, Threshold: 120}
	got := renderSparkline(c)
	if !utf8.ValidString(got) || utf8.RuneCountInString(got) != 4 || !strings.ContainsRune(got, '▏') {
		t.Fatalf("sparkline %q: want valid UTF-8, 3 bars + marker", got)
	}
	atMax := renderSparkline(forecast.Curve{Buckets: []int{1, 3, 2}, Min: 80, Max: 160, Threshold: 160})
	if r := []rune(atMax); len(r) != 4 || r[2] != '▏' {
		t.Fatalf("quote at max = %q, want marker before the last bar", atMax)
	}
	flat := renderSparkline(forecast.Curve{Buckets: []int{5}, Min: 100, Max: 100, Threshold: 100})
	if !strings.ContainsRune(flat, '▏') {
		t.Fatalf("flat series at quote = %q, want marker", flat)
	}
	below := renderSparkline(forecast.Curve{Buckets: []int{1, 3, 2}, Min: 80, Max: 160, Threshold: 79})
	if strings.ContainsRune(below, '▏') {
		t.Fatalf("quote below min = %q, want no marker", below)
	}
}
