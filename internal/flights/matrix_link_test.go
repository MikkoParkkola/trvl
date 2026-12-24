package flights

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// MIK-11550: the ITA Matrix link of a fixed-date round trip. The format
// follows github.com/ak2k/flight-cli (MIT); the clicked address and payload
// below were opened by hand on 2026-12-24 and ended with fares.

// matrixClickedPayload is the decoded search of the clicked link: Amsterdam to
// Barcelona, out 10 and back 14 February 2027, economy, one adult. Each
// comment marks the part of the JSON that follows it.
const matrixClickedPayload = `{"type":"round-trip",` +
	// the one slice: airports
	`"slices":[{"origin":["AMS"],"dest":["BCN"],` +
	// its dates, outbound
	`"dates":{"searchDateType":"specific",` +
	`"departureDate":"2027-02-10","departureDateType":"depart",` +
	// outbound time window
	`"departureDateModifier":"0","departureDatePreferredTimes":[],` +
	// the return
	`"returnDate":"2027-02-14","returnDateType":"depart",` +
	// return time window
	`"returnDateModifier":"0","returnDatePreferredTimes":[]}}],` +
	// cabin and stops
	`"options":{"cabin":"COACH","stops":"-1","extraStops":"1",` +
	// page behaviour
	`"allowAirportChanges":"true","showOnlyAvailable":"true"},` +
	// travellers
	`"pax":{"adults":"1"}}`

const matrixClickedURL = "https://matrix.itasoftware.com/flights?search=" +
	"eyJ0eXBlIjoicm91bmQtdHJpcCIsInNsaWNlcyI6W3sib3JpZ2luIjpbIkFNUyJdLCJkZXN0IjpbIkJDTiJdLCJkYXRlcyI6" +
	"eyJzZWFyY2hEYXRlVHlwZSI6InNwZWNpZmljIiwiZGVwYXJ0dXJlRGF0ZSI6IjIwMjctMDItMTAiLCJkZXBhcnR1cmVEYXRl" +
	"VHlwZSI6ImRlcGFydCIsImRlcGFydHVyZURhdGVNb2RpZmllciI6IjAiLCJkZXBhcnR1cmVEYXRlUHJlZmVycmVkVGltZXMi" +
	"OltdLCJyZXR1cm5EYXRlIjoiMjAyNy0wMi0xNCIsInJldHVybkRhdGVUeXBlIjoiZGVwYXJ0IiwicmV0dXJuRGF0ZU1vZGlm" +
	"aWVyIjoiMCIsInJldHVybkRhdGVQcmVmZXJyZWRUaW1lcyI6W119fV0sIm9wdGlvbnMiOnsiY2FiaW4iOiJDT0FDSCIsInN0" +
	"b3BzIjoiLTEiLCJleHRyYVN0b3BzIjoiMSIsImFsbG93QWlycG9ydENoYW5nZXMiOiJ0cnVlIiwic2hvd09ubHlBdmFpbGFi" +
	"bGUiOiJ0cnVlIn0sInBheCI6eyJhZHVsdHMiOiIxIn19"

func matrixBase() SearchOptions { return SearchOptions{ReturnDate: "2027-02-14"} }

func TestMatrixSearchURLIsTheClickedLink(t *testing.T) {
	got, notCarried := MatrixSearchURL([]string{"AMS"}, []string{"BCN"}, "2027-02-10", matrixBase())
	if got != matrixClickedURL || len(notCarried) != 0 {
		t.Fatalf("url = %q (not carried %v), want the clicked link", got, notCarried)
	}
	raw, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(raw.Query().Get("search"))
	if err != nil {
		t.Fatal(err)
	}
	if string(decoded) != matrixClickedPayload {
		t.Errorf("payload = %s\nwant      %s", decoded, matrixClickedPayload)
	}
}

// The settings a search has that do not change what Matrix would show keep
// the link.
func TestMatrixSearchURLCarriedRows(t *testing.T) {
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
		if got, _ := MatrixSearchURL([]string{"AMS"}, []string{"BCN"}, "2027-02-10", o); got != matrixClickedURL {
			t.Errorf("%s: link = %q, want the clicked link", name, got)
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
		{"business cabin", func(o *SearchOptions) { o.CabinClass = models.Business }},
		{"first cabin", func(o *SearchOptions) { o.CabinClass = models.First }},
		{"premium economy", func(o *SearchOptions) { o.CabinClass = models.PremiumEconomy }},
		{"non-stop only", func(o *SearchOptions) { o.MaxStops = models.NonStop }},
		{"one stop", func(o *SearchOptions) { o.MaxStops = models.OneStop }},
		{"2 adults", func(o *SearchOptions) { o.Adults = 2 }},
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
		{"less emissions", func(o *SearchOptions) { o.LessEmissions = true }},
	}
	for _, c := range cases {
		o := matrixBase()
		c.set(&o)
		got, notCarried := MatrixSearchURL([]string{"AMS"}, []string{"BCN"}, "2027-02-10", o)
		if got != "" {
			t.Errorf("%s: a link was built: %s", c.field, got)
		}
		if !strings.Contains(strings.Join(notCarried, "|"), c.field) {
			t.Errorf("%s: not carried = %v, want the field named", c.field, notCarried)
		}
	}
}

func TestMatrixSearchURLNeedsOneRoundTripBetweenTwoAirports(t *testing.T) {
	cases := []struct {
		name        string
		origins, to []string
		date, ret   string
		named       string
	}{
		{"one-way", []string{"AMS"}, []string{"BCN"}, "2027-02-10", "", "one-way"},
		{"airport list origin", []string{"AMS", "RTM"}, []string{"BCN"}, "2027-02-10", "2027-02-14", "airport list"},
		{"airport list destination", []string{"AMS"}, []string{"BCN", "GRO"}, "2027-02-10", "2027-02-14", "airport list"},
		{"no origin", nil, []string{"BCN"}, "2027-02-10", "2027-02-14", "airport"},
		{"bad date", []string{"AMS"}, []string{"BCN"}, "10/02/2027", "2027-02-14", "date"},
		{"bad return date", []string{"AMS"}, []string{"BCN"}, "2027-02-10", "soon", "date"},
		{"bad airport code", []string{"AMSTERDAM"}, []string{"BCN"}, "2027-02-10", "2027-02-14", "airport"},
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
	AttachMatrixLink(res, []string{"AMS"}, []string{"BCN"}, "2027-02-10", matrixBase(), nil)
	if res.MatrixURL != matrixClickedURL {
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
	AttachMatrixLink(skipped, []string{"AMS"}, []string{"BCN"}, "2027-02-10", SearchOptions{}, nil) // one-way
	if skipped.MatrixURL != "" || skipped.MatrixNote != "" {
		t.Errorf("a one-way search got a link: %+v", skipped)
	}
	AttachMatrixLink(nil, []string{"AMS"}, []string{"BCN"}, "2027-02-10", matrixBase(), nil) // must not panic

	limited := &models.FlightSearchResult{Success: true}
	AttachMatrixLink(limited, []string{"AMS"}, []string{"BCN"}, "2027-02-10", matrixBase(), []string{"saved flight budget"})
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

// An address with base64 padding keeps its "=" and "+" escaped and its "/".
func TestMatrixSearchURLEscapesPaddingLikeMatrix(t *testing.T) {
	got, _ := MatrixSearchURL([]string{"HEL"}, []string{"CDG"}, "2027-03-01", SearchOptions{ReturnDate: "2027-03-05"})
	query := strings.TrimPrefix(got, "https://matrix.itasoftware.com/flights?search=")
	if strings.ContainsAny(query, "+=") {
		t.Errorf("query %q has an unescaped + or =", query)
	}
	raw, err := url.QueryUnescape(query)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || !strings.Contains(string(decoded), `"origin":["HEL"]`) {
		t.Errorf("the address does not decode to the search: %v %s", err, decoded)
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
	AttachMatrixLink(res, []string{"AMS"}, []string{"BCN"}, "2027-02-10", matrixBase(), nil)
	if res.MatrixURL == "" {
		t.Fatal("no link was built")
	}
	if attempts != 0 {
		t.Fatalf("building the link made %d outbound request(s)", attempts)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
