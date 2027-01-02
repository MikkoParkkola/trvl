package flights

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// MIK-11550: the ITA Matrix link of a fixed-date round trip. The format
// follows github.com/ak2k/flight-cli (MIT); trvl's encoder is its own.

func matrixBase() SearchOptions { return SearchOptions{ReturnDate: "2027-03-05"} }

// matrixDefault is the link of the plain search the tests below vary.
func matrixDefault(t *testing.T) string {
	t.Helper()
	got, notCarried := MatrixSearchURL([]string{"HEL"}, []string{"CDG"}, "2027-03-01", matrixBase())
	if got == "" || len(notCarried) != 0 {
		t.Fatalf("the plain round trip got no link (not carried %v)", notCarried)
	}
	return got
}

// decodeMatrixSearch opens the address the encoder built and returns the
// search it carries, so each value can be checked on its own.
func decodeMatrixSearch(t *testing.T, link string) map[string]any {
	t.Helper()
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "https" || parsed.Host != "matrix.itasoftware.com" || parsed.Path != "/flights" {
		t.Fatalf("address = %s, want https, matrix.itasoftware.com, /flights", link)
	}
	raw, err := base64.StdEncoding.DecodeString(parsed.Query().Get("search"))
	if err != nil {
		t.Fatalf("the search parameter is not base64: %v", err)
	}
	var search map[string]any
	if err := json.Unmarshal(raw, &search); err != nil {
		t.Fatalf("the search parameter is not JSON: %v", err)
	}
	return search
}

func TestMatrixSearchURLCarriesTheSearch(t *testing.T) {
	search := decodeMatrixSearch(t, matrixDefault(t))
	if search["type"] != "round-trip" {
		t.Errorf("type = %v", search["type"])
	}
	slices, _ := search["slices"].([]any)
	if len(slices) != 1 {
		t.Fatalf("slices = %v, want one", search["slices"])
	}
	slice, _ := slices[0].(map[string]any)
	if got, _ := slice["origin"].([]any); len(got) != 1 || got[0] != "HEL" {
		t.Errorf("origin = %v", slice["origin"])
	}
	if got, _ := slice["dest"].([]any); len(got) != 1 || got[0] != "CDG" {
		t.Errorf("dest = %v", slice["dest"])
	}
	dates, _ := slice["dates"].(map[string]any)
	for key, want := range map[string]string{
		"searchDateType": "specific",
		"departureDate":  "2027-03-01",
		"returnDate":     "2027-03-05",
	} {
		if dates[key] != want {
			t.Errorf("dates.%s = %v, want %s", key, dates[key], want)
		}
	}
	options, _ := search["options"].(map[string]any)
	if options["cabin"] != "COACH" || options["stops"] != "-1" {
		t.Errorf("options = %v, want economy and any number of stops", options)
	}
	pax, _ := search["pax"].(map[string]any)
	if pax["adults"] != "1" {
		t.Errorf("pax = %v, want one adult", pax)
	}
}

// Another route and other dates change only what they should.
func TestMatrixSearchURLFollowsTheRequest(t *testing.T) {
	link, notCarried := MatrixSearchURL([]string{"LHR"}, []string{"NRT"}, "2027-06-12", SearchOptions{ReturnDate: "2027-06-26"})
	if link == "" || len(notCarried) != 0 {
		t.Fatalf("no link (not carried %v)", notCarried)
	}
	search := decodeMatrixSearch(t, link)
	slice, _ := search["slices"].([]any)[0].(map[string]any)
	dates, _ := slice["dates"].(map[string]any)
	if o, _ := slice["origin"].([]any); o[0] != "LHR" {
		t.Errorf("origin = %v", slice["origin"])
	}
	if d, _ := slice["dest"].([]any); d[0] != "NRT" {
		t.Errorf("dest = %v", slice["dest"])
	}
	if dates["departureDate"] != "2027-06-12" || dates["returnDate"] != "2027-06-26" {
		t.Errorf("dates = %v", dates)
	}
}

// An address that carries base64 padding keeps "=" and "+" escaped and leaves
// "/" as it is.
func TestMatrixSearchURLEscapesLikeAQueryValue(t *testing.T) {
	for _, route := range [][2]string{{"HEL", "CDG"}, {"AMS", "BCN"}, {"LHR", "NRT"}, {"ARN", "OSL"}} {
		link, _ := MatrixSearchURL([]string{route[0]}, []string{route[1]}, "2027-03-01", matrixBase())
		query := strings.TrimPrefix(link, "https://matrix.itasoftware.com/flights?search=")
		if strings.ContainsAny(query, "+=") {
			t.Errorf("%v: query %q has an unescaped + or =", route, query)
		}
		raw, err := url.QueryUnescape(query)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := base64.StdEncoding.DecodeString(raw); err != nil {
			t.Errorf("%v: the query does not decode: %v", route, err)
		}
	}
}

// The settings a search has that do not change what Matrix would show keep
// the link.
func TestMatrixSearchURLCarriedRows(t *testing.T) {
	want := matrixDefault(t)
	carried := map[string]func(*SearchOptions){
		"economy named":    func(o *SearchOptions) { o.CabinClass = models.Economy },
		"one adult named":  func(o *SearchOptions) { o.Adults = 1 },
		"any stops named":  func(o *SearchOptions) { o.MaxStops = models.AnyStops },
		"sort order":       func(o *SearchOptions) { o.SortBy = models.SortDepartureTime },
		"no hacks":         func(o *SearchOptions) { o.NoHacks = true },
		"suppressed hacks": func(o *SearchOptions) { o.SuppressedHacks = []string{"hidden_city"} },
		"first result":     func(o *SearchOptions) { o.FirstResult = true },
		"ranking currency": func(o *SearchOptions) { o.RankingCurrency = "EUR" },
	}
	for name, set := range carried {
		o := matrixBase()
		set(&o)
		if got, _ := MatrixSearchURL([]string{"HEL"}, []string{"CDG"}, "2027-03-01", o); got != want {
			t.Errorf("%s: link = %q, want %q", name, got, want)
		}
	}
}

// Every other set field suppresses the link and is named: never a link to a
// different search.
func TestMatrixSearchURLSuppressedBy(t *testing.T) {
	cases := []struct {
		field string
		set   func(*SearchOptions)
	}{
		{"first cabin", func(o *SearchOptions) { o.CabinClass = models.First }},
		{"premium economy", func(o *SearchOptions) { o.CabinClass = models.PremiumEconomy }},
		{"one stop", func(o *SearchOptions) { o.MaxStops = models.OneStop }},
		{"airlines", func(o *SearchOptions) { o.Airlines = []string{"KL"} }},
		{"alliances", func(o *SearchOptions) { o.Alliances = []string{"SKYTEAM"} }},
		{"flexible departure", func(o *SearchOptions) { o.DepartureFlexDays = 2 }},
		{"flexible return", func(o *SearchOptions) { o.ReturnFlexDays = 1 }},
		{"currency", func(o *SearchOptions) { o.Currency = "EUR" }},
		{"price limit", func(o *SearchOptions) { o.MaxPrice = 300 }},
		{"duration limit", func(o *SearchOptions) { o.MaxDuration = 600 }},
		{"carry-on bags", func(o *SearchOptions) { o.CarryOnBags = 1 }},
		{"checked bags", func(o *SearchOptions) { o.CheckedBags = 1 }},
		{"free checked bag", func(o *SearchOptions) { o.RequireCheckedBag = true }},
		{"exclude basic economy", func(o *SearchOptions) { o.ExcludeBasic = true }},
		{"earliest departure", func(o *SearchOptions) { o.DepartAfter = "06:00" }},
		{"latest departure", func(o *SearchOptions) { o.DepartBefore = "22:00" }},
		{"landing time", func(o *SearchOptions) { o.Arrive.Before = "18:00" }},
		{"return departure", func(o *SearchOptions) { o.ReturnDepart.After = "17:00" }},
		{"return landing", func(o *SearchOptions) { o.ReturnArrive.Before = "23:00" }},
		{"layover filter", func(o *SearchOptions) { o.LayoverAt = []string{"FRA"} }},
		{"layover filter", func(o *SearchOptions) { o.MinLayover = 90 }},
		{"less emissions", func(o *SearchOptions) { o.LessEmissions = true }},
	}
	for _, c := range cases {
		o := matrixBase()
		c.set(&o)
		got, notCarried := MatrixSearchURL([]string{"HEL"}, []string{"CDG"}, "2027-03-01", o)
		if got != "" {
			t.Errorf("%s: a link was built: %s", c.field, got)
		}
		if !strings.Contains(strings.Join(notCarried, "|"), c.field) {
			t.Errorf("%s: not carried = %v, want the field named", c.field, notCarried)
		}
	}
}

// The settings opened by hand on Matrix that ended with fares, each with the
// values its address carried.
func TestMatrixSearchURLCarriesTheProvenSettings(t *testing.T) {
	for name, c := range map[string]struct {
		from, to []string
		opts     SearchOptions
		want     map[string]string // field of the decoded search, as printed by %v
	}{
		"one way, two adults, business": {
			[]string{"HEL"}, []string{"CDG"}, SearchOptions{Adults: 2, CabinClass: models.Business},
			map[string]string{"type": "one-way", "returnDate": "", "cabin": "BUSINESS", "stops": "-1", "extraStops": "1", "adults": "2", "origin": "[HEL]", "dest": "[CDG]"},
		},
		"round trip, airport lists, non-stop": {
			[]string{"HEL", "TKU"}, []string{"CDG", "ORY"}, SearchOptions{ReturnDate: "2027-03-05", MaxStops: models.NonStop},
			map[string]string{"type": "round-trip", "returnDate": "2027-03-05", "cabin": "COACH", "stops": "0", "extraStops": "-1", "adults": "1", "origin": "[HEL TKU]", "dest": "[CDG ORY]"},
		},
	} {
		link, notCarried := MatrixSearchURL(c.from, c.to, "2027-03-01", c.opts)
		if link == "" {
			t.Errorf("%s: no link (not carried %v)", name, notCarried)
			continue
		}
		search := decodeMatrixSearch(t, link)
		flat := map[string]any{"type": search["type"]}
		slice, _ := search["slices"].([]any)[0].(map[string]any)
		for _, part := range []any{slice, slice["dates"], search["options"], search["pax"]} {
			fields, _ := part.(map[string]any)
			maps.Copy(flat, fields)
		}
		for field, want := range c.want {
			if got := fmt.Sprint(flat[field]); got != want {
				t.Errorf("%s: %s = %q, want %q", name, field, got, want)
			}
		}
	}
}

func TestMatrixSearchURLNeedsAirportsAndDates(t *testing.T) {
	cases := []struct {
		name        string
		origins, to []string
		date, ret   string
		named       string
	}{
		{"bad code in a list", []string{"HEL"}, []string{"CDG", "PARIS"}, "2027-03-01", "2027-03-05", "airport"},
		{"no origin", nil, []string{"CDG"}, "2027-03-01", "2027-03-05", "airport"},
		{"bad date", []string{"HEL"}, []string{"CDG"}, "01/03/2027", "2027-03-05", "date"},
		{"bad return date", []string{"HEL"}, []string{"CDG"}, "2027-03-01", "soon", "date"},
		{"bad airport code", []string{"HELSINKI"}, []string{"CDG"}, "2027-03-01", "2027-03-05", "airport"},
	}
	for _, c := range cases {
		got, notCarried := MatrixSearchURL(c.origins, c.to, c.date, SearchOptions{ReturnDate: c.ret})
		if got != "" {
			t.Errorf("%s: a link was built: %s", c.name, got)
		}
		if !strings.Contains(strings.Join(notCarried, "|"), c.named) {
			t.Errorf("%s: not carried = %v, want %q named", c.name, notCarried, c.named)
		}
	}
}

func TestAttachMatrixLinkSetsTheResultFields(t *testing.T) {
	res := &models.FlightSearchResult{Success: true}
	AttachMatrixLink(res, []string{"HEL"}, []string{"CDG"}, "2027-03-01", matrixBase(), nil)
	if res.MatrixURL != matrixDefault(t) {
		t.Errorf("MatrixURL = %q", res.MatrixURL)
	}
	for _, want := range []string{"ITA Matrix", "your browser", "sends nothing", "published fares", "cannot be booked there"} {
		if !strings.Contains(res.MatrixNote, want) {
			t.Errorf("MatrixNote %q lacks %q", res.MatrixNote, want)
		}
	}
	if strings.Contains(res.MatrixNote, "https://") {
		t.Errorf("the note must not repeat the address: %q", res.MatrixNote)
	}

	skipped := &models.FlightSearchResult{Success: true}
	AttachMatrixLink(skipped, []string{"HEL"}, []string{"CDG"}, "2027-03-01", SearchOptions{MaxPrice: 300}, nil)
	if skipped.MatrixURL != "" || skipped.MatrixNote != "" {
		t.Errorf("a search with a price limit got a link: %+v", skipped)
	}
	AttachMatrixLink(nil, []string{"HEL"}, []string{"CDG"}, "2027-03-01", matrixBase(), nil) // must not panic

	limited := &models.FlightSearchResult{Success: true}
	AttachMatrixLink(limited, []string{"HEL"}, []string{"CDG"}, "2027-03-01", matrixBase(), []string{"saved flight budget"})
	if limited.MatrixURL != "" || limited.MatrixNote != "" {
		t.Errorf("a search under a limit Matrix cannot carry got a link: %+v", limited)
	}
}

func TestSavedLimitNames(t *testing.T) {
	if got := SavedLimitNames(nil, false); len(got) != 0 {
		t.Errorf("no preferences named %v", got)
	}
	if got := SavedLimitNames(&preferences.Preferences{}, false); len(got) != 0 {
		t.Errorf("empty preferences named %v", got)
	}
	budget := &preferences.Preferences{BudgetFlightMax: 400}
	if got := SavedLimitNames(budget, false); len(got) != 1 || !strings.Contains(got[0], "budget") {
		t.Errorf("a saved budget named %v", got)
	}
	if got := SavedLimitNames(budget, true); len(got) != 0 {
		t.Errorf("an explicit price limit replaces the saved budget, named %v", got)
	}
	window := &preferences.Preferences{FlightTimeEarliest: "06:00"}
	if got := SavedLimitNames(window, true); len(got) != 1 || !strings.Contains(got[0], "time window") {
		t.Errorf("a saved time window named %v", got)
	}
}

// The link is built from the request alone: it makes no connection.
func TestMatrixLinkMakesNoConnection(t *testing.T) {
	var attempts int
	orig := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		attempts++
		return nil, http.ErrHandlerTimeout
	})
	t.Cleanup(func() { http.DefaultTransport = orig })

	res := &models.FlightSearchResult{Success: true}
	AttachMatrixLink(res, []string{"HEL"}, []string{"CDG"}, "2027-03-01", matrixBase(), nil)
	if res.MatrixURL == "" {
		t.Fatal("no link was built")
	}
	if attempts != 0 {
		t.Fatalf("building the link made %d outbound request(s)", attempts)
	}
}

// matrixCheckedOptions are the SearchOptions fields MatrixSearchURL reads: a
// value it cannot carry suppresses the link. matrixIgnoredOptions are the ones
// it leaves alone, each with the reason the search Matrix would show does not
// depend on it.
var matrixCheckedOptions = []string{
	"ReturnDate", "CabinClass", "MaxStops", "Airlines", "Adults",
	"DepartureFlexDays", "ReturnFlexDays", "Currency", "MaxPrice", "MaxDuration",
	"CarryOnBags", "CheckedBags", "ExcludeBasic", "Alliances", "DepartAfter",
	"DepartBefore", "LayoverAt", "MinLayover", "Arrive", "ReturnDepart", "ReturnArrive", "LessEmissions", "RequireCheckedBag",
}

var matrixIgnoredOptions = map[string]string{
	"kiwiOneTicket":    "shapes a Kiwi request only; set by SearchKiwiAnyDates, never by a caller",
	"kiwiStays":        "widens a Kiwi request only; set inside the date view, never by a caller",
	"SortBy":           "only orders trvl's own list",
	"RankingCurrency":  "only converts the fares trvl shows; Matrix prices in its own currency",
	"FirstResult":      "only cuts trvl's list to its first fare",
	"NoHacks":          "switches trvl's own savings engine off or on",
	"SuppressedHacks":  "names trvl's own savings categories to leave out",
	"Stealth":          "the transport trvl uses for Google, not the search",
	"ProviderTimeout":  "how long trvl waits for each provider",
	"SearchOverride":   "a test seam",
	"suppressAFKLM":    "internal: skips one provider inside trvl's round trip",
	"afklmNewProvider": "internal test seam",
	"afklmTestFlights": "internal test seam",
	"wizzHost":         "internal test seam",
	"transaviaHost":    "internal test seam",
}

// A field added to SearchOptions later must be decided: either the link reads
// it, or it is listed with the reason it cannot change the search on Matrix.
func TestEverySearchOptionIsDecidedForTheMatrixLink(t *testing.T) {
	checked := map[string]bool{}
	for _, name := range matrixCheckedOptions {
		checked[name] = true
	}
	typ := reflect.TypeOf(SearchOptions{})
	for i := 0; i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		_, ignored := matrixIgnoredOptions[name]
		if checked[name] == ignored {
			t.Errorf("SearchOptions.%s must be in exactly one of matrixCheckedOptions and matrixIgnoredOptions", name)
		}
	}
	for name := range checked {
		if _, ok := typ.FieldByName(name); !ok {
			t.Errorf("matrixCheckedOptions names %s, which is not a SearchOptions field", name)
		}
	}
	for name, why := range matrixIgnoredOptions {
		if _, ok := typ.FieldByName(name); !ok {
			t.Errorf("matrixIgnoredOptions names %s, which is not a SearchOptions field", name)
		}
		if why == "" {
			t.Errorf("matrixIgnoredOptions[%s] has no reason", name)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
