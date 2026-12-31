package destinations

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/text/language"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// refusal is how a retired service answered in December 2026: status 200 and no data.
const refusal = `{"success":false,"data":null,"errors":[{"message":"deprecated"}]}`

func TestCountryTableIsComplete(t *testing.T) {
	// Codes the language library knows that are no country of their own today.
	retired := strings.Fields("AC AN CP CQ CS DG EA EZ FQ IC NT PC SU TA UN YU")
	noCapital := strings.Fields("AQ BV EH HK HM IO MO TK UM")
	regions := []string{"Africa", "Americas", "Antarctic", "Asia", "Europe", "Oceania"}
	threeCapitals := regexp.MustCompile(`^[A-Z]{3}$`)

	var expected []string
	for first := 'A'; first <= 'Z'; first++ {
		for second := 'A'; second <= 'Z'; second++ {
			code := string(first) + string(second)
			region, err := language.ParseRegion(code)
			if err == nil && region.IsCountry() && region.Canonicalize().String() == code && !slices.Contains(retired, code) {
				expected = append(expected, code)
			}
		}
	}
	if len(expected) != 250 || len(countries) != 250 {
		t.Errorf("%d countries expected, %d rows, want 250 of both", len(expected), len(countries))
	}
	if rows := strings.Count(countriesTSV, "\n") - strings.Count(countriesTSV, "#"); rows != 250 {
		t.Errorf("%d rows in the file, want 250: a code is there twice", rows)
	}
	for _, code := range expected {
		c, ok := countries[code]
		if !ok || c.Name == "" || c.Code != code || !slices.Contains(regions, c.Region) {
			t.Errorf("%s: row %v, name %q, code %q, region %q", code, ok, c.Name, c.Code, c.Region)
		}
		if (c.Capital == "") != slices.Contains(noCapital, code) {
			t.Errorf("%s: capital %q does not agree with the list of places without one", code, c.Capital)
		}
		if (len(c.Currencies) == 0) != (code == "AQ") {
			t.Errorf("%s: currencies %v", code, c.Currencies)
		}
		for _, cur := range c.Currencies {
			if !threeCapitals.MatchString(cur) {
				t.Errorf("%s: %q is not a currency code", code, cur)
			}
		}
	}
}

func TestFetchCountry(t *testing.T) {
	for code, want := range map[string]string{
		"DE": "Germany Berlin EUR",
		"cz": "Czechia Prague CZK",
		"JP": "Japan Tokyo JPY",
		"EG": "Egypt Cairo EGP",
		"CU": "Cuba Havana CUP",
		"NL": "Netherlands Amsterdam EUR",
		"ZA": "South Africa Pretoria ZAR",
		"XK": "Kosovo Pristina EUR",
	} {
		c, err := FetchCountry(code)
		if err != nil {
			t.Errorf("%s: %v", code, err)
		} else if got := c.Name + " " + c.Capital + " " + c.Currencies[0]; got != want {
			t.Errorf("%s = %s, want %s", code, got, want)
		}
	}
	for _, code := range []string{"", "ZZ", "DEU"} {
		if c, err := FetchCountry(code); err == nil {
			t.Errorf("%q gave %+v, want an error", code, c)
		}
	}
}

func readTestdata(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// Every title of the list read on 2026-12-31 must reach exactly the code a person read for it.
func TestAdvisoryTitlesReachTheirCountry(t *testing.T) {
	expected := map[string]string{}
	lines := strings.Split(strings.TrimSpace(readTestdata(t, "travel_advisory_codes.tsv")), "\n")
	if len(lines) != 217 {
		t.Fatalf("%d titles, want 217", len(lines))
	}
	for _, line := range lines {
		title, want, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if want == "-" {
			want = frenchWestIndies
		}
		expected[title] = want
		if got, known := advisoryCountry(title); !known || got != want {
			t.Errorf("%s: %q (known %v), want %q", title, got, known, want)
		}
	}
	// 218 entries, of which Tonga is there twice: all but one are kept, and none is unknown.
	list, err := parseAdvisories([]byte(readTestdata(t, "travel_advisories.json")))
	if err != nil {
		t.Fatal(err)
	}
	kept := 0
	for code, entries := range list {
		for _, e := range entries {
			kept++
			if e.level == 0 || expected[e.area] != code || code == "" {
				t.Errorf("%s is under %q with level %d", e.area, code, e.level)
			}
		}
	}
	if kept != 217 {
		t.Errorf("%d entries kept, want 217", kept)
	}
}

func safetyIn(t *testing.T, list map[string][]advisoryEntry, code string) models.SafetyInfo {
	t.Helper()
	s, err := safetyFrom(list, code)
	if err != nil {
		t.Errorf("%s: %v", code, err)
	}
	return s
}

// An entry that cannot be read must never leave a milder answer behind.
func TestUnreadableAdviceIsMissingNotMilder(t *testing.T) {
	saved := readTestdata(t, "travel_advisories.json")
	for name, tc := range map[string]struct{ old, changed, missing string }{
		"no level":  {"Gaza - Level 4: Do Not Travel", "Gaza - See the page", "PS"},
		"new name":  {"Yemen - Level", "Republic of Yemen - Level", "YE"},
		"new level": {"Yemen - Level 4", "Yemen - Level 5", "YE"},
		// The West Bank's milder level must not stand for Gaza.
		"new name of one area": {"Gaza - Level", "Gaza Strip - Level", "PS"},
	} {
		if !strings.Contains(saved, tc.old) {
			t.Fatalf("%s: %q is not in the saved list", name, tc.old)
		}
		list, err := parseAdvisories([]byte(strings.Replace(saved, tc.old, tc.changed, 1)))
		if err != nil {
			t.Fatal(err)
		}
		if s, err := safetyFrom(list, tc.missing); err == nil {
			t.Errorf("%s: %+v, want an error", name, s)
		}
		if s := safetyIn(t, list, "DE"); s.Level != 2 {
			t.Errorf("%s: Germany = %+v", name, s)
		}
	}
}

func TestOfTwoEntriesAnUnreadableOneIsNotPassedOver(t *testing.T) {
	saved := strings.TrimPrefix(strings.TrimSpace(readTestdata(t, "travel_advisories.json")), "[")
	for name, first := range map[string]string{
		"newer, no level": `{"Title":"Yemen - See the page","Updated":"2027-02-01T19:00:00-05:00"}`,
		"no date":         `{"Title":"Yemen - Level 4: Do Not Travel","Updated":"soon"}`,
	} {
		list, err := parseAdvisories([]byte("[" + first + "," + saved))
		if err != nil {
			t.Fatal(err)
		}
		if s, err := safetyFrom(list, "YE"); err == nil {
			t.Errorf("%s: %+v, want an error", name, s)
		}
	}
}

func TestGroupAdviceServesAMemberWithoutItsOwn(t *testing.T) {
	saved := strings.Replace(readTestdata(t, "travel_advisories.json"), "Guadeloupe - Level", "Martinique - Level", 1)
	list, err := parseAdvisories([]byte(saved))
	if err != nil {
		t.Fatal(err)
	}
	if s := safetyIn(t, list, "GP"); s.Level != 1 || !strings.HasPrefix(s.Advisory, "French West Indies: ") {
		t.Errorf("Guadeloupe = %+v", s)
	}
	if s := safetyIn(t, list, "MQ"); strings.Contains(s.Advisory, "Indies") {
		t.Errorf("Martinique = %+v, want its own entry", s)
	}
}

func TestParseAdvisories(t *testing.T) {
	list, err := parseAdvisories([]byte(readTestdata(t, "travel_advisories.json")))
	if err != nil {
		t.Fatal(err)
	}
	de := safetyIn(t, list, "DE")
	if de.Level != 2 || de.LevelMax != 4 || de.Advisory != "Exercise Increased Caution" || de.Source != "US State Department" {
		t.Errorf("Germany = %+v", de)
	}
	if !strings.HasPrefix(de.URL, "https://travel.state.gov/") || !regexp.MustCompile(`^20\d\d-\d\d-\d\d$`).MatchString(de.LastUpdated) {
		t.Errorf("Germany: page %q, updated %q", de.URL, de.LastUpdated)
	}
	// Two areas with different levels: neither level may stand for the whole.
	both := safetyIn(t, list, "PS")
	if both.Level != 0 || both.LevelMax != 0 || both.URL != "" ||
		!regexp.MustCompile(`^Gaza: Level 4 - Do Not Travel \(updated 2026-08-25, https:\S+xgz.html\); The West Bank: Level 3 - Reconsider Travel \(updated 2026-08-25, https:\S+xwb.html\)$`).MatchString(both.Advisory) {
		t.Errorf("Gaza and the West Bank = %+v", both)
	}
	if bq := safetyIn(t, list, "BQ"); bq.Level != 1 || !strings.Contains(bq.Advisory, "Bonaire") || !strings.Contains(bq.Advisory, "Saba") {
		t.Errorf("Caribbean Netherlands = %+v", bq)
	}
	us := safetyIn(t, list, "US")
	if us.Level != 0 || us.Source == "" || us.Advisory != "No advice published for this place." {
		t.Errorf("United States = %+v", us)
	}
}

func TestSameTitleTwiceTheNewestCounts(t *testing.T) {
	older := advisoryItem{Title: "Tonga - Level 2: Exercise Increased Caution", Updated: "2027-01-01T19:00:00-05:00"}
	newer := advisoryItem{Title: "Tonga - Level 3: Reconsider Travel", Updated: "2027-02-01T19:00:00-05:00"}
	var saved []advisoryItem
	if err := json.Unmarshal([]byte(readTestdata(t, "travel_advisories.json")), &saved); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][]advisoryItem{{older, newer}, {newer, older}} {
		body, _ := json.Marshal(slices.Concat(pair, saved))
		list, err := parseAdvisories(body)
		if err != nil {
			t.Fatal(err)
		}
		if got := safetyIn(t, list, "TO"); got.Level != 3 {
			t.Errorf("Tonga = %+v, want the newer level 3", got)
		}
	}
}

// answer points one source at a server that gives every request the same answer.
func answer(t *testing.T, redirect func(string) string, status int, body string) {
	t.Helper()
	srv := testutil.NewMockServer(map[string]testutil.MockResponse{"/": {StatusCode: status, Body: body}})
	prev := redirect(srv.URL)
	t.Cleanup(func() {
		redirect(prev)
		srv.Close()
	})
}

func TestFetchSafetyFailureIsAnErrorAndIsNotKept(t *testing.T) {
	saved := readTestdata(t, "travel_advisories.json")
	one := `{"Title":"Germany - Level 2: Exercise Increased Caution","Updated":"2027-01-01T19:00:00-05:00"}`
	for name, tc := range map[string]testutil.MockResponse{
		"server error":   {StatusCode: 500, Body: saved},
		"not JSON":       {Body: "<html>moved</html>"},
		"refusal as 200": {Body: refusal},
		"empty list":     {Body: "[]"},
		"one place":      {Body: "[" + strings.Repeat(one+",", 200) + one + "]"},
		"other titles":   {Body: strings.ReplaceAll(saved, "Level", "Stage")},
		"no dates":       {Body: strings.ReplaceAll(saved, `"Updated": "20`, `"Updated": "soon 20`)},
	} {
		t.Run(name, func(t *testing.T) {
			clearAllCaches()
			defer clearAllCaches()
			answer(t, setTestTravelAdvisoryURL, tc.StatusCode, tc.Body)
			if s, err := FetchSafety(context.Background(), "DE"); err == nil {
				t.Fatalf("got %+v, want an error", s)
			}
			answer(t, setTestTravelAdvisoryURL, 200, saved)
			if s, err := FetchSafety(context.Background(), "DE"); err != nil || s.Level != 2 {
				t.Errorf("after the service came back: %+v, %v", s, err)
			}
		})
	}
}

func TestFetchSafetyKeepsTheWholeList(t *testing.T) {
	clearAllCaches()
	defer clearAllCaches()
	answer(t, setTestTravelAdvisoryURL, 200, readTestdata(t, "travel_advisories.json"))
	if _, err := FetchSafety(context.Background(), "DE"); err != nil {
		t.Fatal(err)
	}
	answer(t, setTestTravelAdvisoryURL, 500, "")
	for _, code := range []string{"jp", "US"} {
		if _, err := FetchSafety(context.Background(), code); err != nil {
			t.Errorf("%s was asked again: %v", code, err)
		}
	}
}

func TestFetchCurrencyWithoutRatesIsAnError(t *testing.T) {
	clearAllCaches()
	for _, body := range []string{refusal, `{"base":"USD","rates":{"JPY":157.1}}`} {
		answer(t, setTestExchangeRateURL, 200, body)
		if c, err := FetchCurrency(context.Background(), "JPY"); err == nil {
			t.Errorf("%s gave %+v, want an error", body, c)
		}
	}
}

func tokyo(t *testing.T) (*models.DestinationInfo, string) {
	t.Helper()
	info, err := GetDestinationInfo(context.Background(), "Tokyo", models.DateRange{CheckIn: "2026-06-15", CheckOut: "2026-06-18"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	return info, string(out)
}

func TestMissingFactsAreNamed(t *testing.T) {
	for name, redirect := range map[string]func(string) string{
		"weather":  setTestOpenMeteoURL,
		"holidays": setTestNagerDateURL,
		"safety":   setTestTravelAdvisoryURL,
		"currency": setTestExchangeRateURL,
	} {
		t.Run(name, func(t *testing.T) {
			defer mockAPIs(t)()
			answer(t, redirect, 200, refusal)
			info, out := tokyo(t)
			if !slices.Equal(info.Missing, []string{name}) {
				t.Errorf("missing = %v, want [%s]", info.Missing, name)
			}
			if info.Country.Name != "Japan" || info.Currency.LocalCurrency != "JPY" {
				t.Errorf("country %+v, currency %+v", info.Country, info.Currency)
			}
			if name == "safety" && strings.Contains(out, `"level"`) {
				t.Errorf("a level without advice: %s", out)
			}
		})
	}

	t.Run("no rate for the currency", func(t *testing.T) {
		defer mockAPIs(t)()
		for _, rates := range []string{`{"USD":1.08}`, `{"JPY":-3}`} {
			clearAllCaches()
			answer(t, setTestExchangeRateURL, 200, `{"base":"EUR","rates":`+rates+`}`)
			info, _ := tokyo(t)
			if !slices.Equal(info.Missing, []string{"currency"}) || info.Currency.LocalCurrency != "JPY" || info.Currency.ExchangeRate != 0 {
				t.Errorf("%s: missing %v, currency %+v", rates, info.Missing, info.Currency)
			}
		}
	})

	t.Run("nothing", func(t *testing.T) {
		defer mockAPIs(t)()
		if _, out := tokyo(t); strings.Contains(out, `"missing"`) {
			t.Errorf("missing named without a failure: %s", out)
		}
	})

	t.Run("unknown country", func(t *testing.T) {
		defer mockAPIs(t)()
		answer(t, setTestNominatimURL, 200, `[{"lat":"0","lon":"0","display_name":"Open sea"}]`)
		info, out := tokyo(t)
		if !strings.Contains(out, `"languages":[]`) || !strings.Contains(out, `"currencies":[]`) {
			t.Errorf("a list is null: %s", out)
		}
		if want := []string{"country", "currency", "holidays", "safety"}; !slices.Equal(info.Missing, want) {
			t.Errorf("missing = %v, want %v", info.Missing, want)
		}
	})
}

// The currency used to wait for the country, which came from the network.
func TestCurrencyIsAskedAlongsideTheWeather(t *testing.T) {
	defer mockAPIs(t)()
	asked := make(chan struct{})
	both := http.NewServeMux()
	both.HandleFunc("/rates", func(http.ResponseWriter, *http.Request) { close(asked) })
	both.HandleFunc("/weather", func(http.ResponseWriter, *http.Request) {
		select {
		case <-asked:
		case <-time.After(5 * time.Second):
			t.Error("the currency waited for the weather")
		}
	})
	srv := httptest.NewServer(both)
	defer srv.Close()
	setTestExchangeRateURL(srv.URL + "/rates")
	setTestOpenMeteoURL(srv.URL + "/weather")
	tokyo(t)
}

// Every command-line run is a new process, and the service refuses more than a few requests in a row.
func TestSafetyListIsKeptOnDiskForADay(t *testing.T) {
	file := filepath.Join(t.TempDir(), "cache", "travel-advisories.json")
	defer func(prev func() string) { advisoryFile = prev }(advisoryFile)
	advisoryFile = func() string { return file }
	defer clearAllCaches()
	// ask answers like a new process: nothing in memory.
	ask := func() (models.SafetyInfo, error) {
		clearAllCaches()
		return FetchSafety(context.Background(), "DE")
	}

	answer(t, setTestTravelAdvisoryURL, 200, readTestdata(t, "travel_advisories.json"))
	first, err := ask()
	if err != nil {
		t.Fatal(err)
	}
	answer(t, setTestTravelAdvisoryURL, 429, "")
	valid, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := ask(); err != nil || again != first {
		t.Errorf("second run = %+v, %v; want %+v from the file", again, err, first)
	}
	for name, spoil := range map[string]func() error{
		"a day old":  func() error { return os.Chtimes(file, time.Time{}, time.Now().Add(-25*time.Hour)) },
		"unreadable": func() error { return os.WriteFile(file, []byte("{"), 0o600) },
		"tomorrow":   func() error { return os.Chtimes(file, time.Time{}, time.Now().Add(25*time.Hour)) },
	} {
		if err := os.WriteFile(file, valid, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := spoil(); err != nil {
			t.Fatal(err)
		}
		if s, err := ask(); err == nil {
			t.Errorf("%s: %+v came from the file", name, s)
		}
	}
}

func TestSafetyListIsAskedForOnceAtATime(t *testing.T) {
	clearAllCaches()
	defer clearAllCaches()
	saved := readTestdata(t, "travel_advisories.json")
	var asked atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		time.Sleep(50 * time.Millisecond)
		_, _ = io.WriteString(w, saved)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer setTestTravelAdvisoryURL(setTestTravelAdvisoryURL(srv.URL))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := FetchSafety(context.Background(), "DE"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if asked.Load() != 1 {
		t.Errorf("%d requests, want 1", asked.Load())
	}
}
