package lounges

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const finland = "/en-GB/lounges/finland"

// scripted puts data into a page the way the site does, cut into two calls.
func scripted(data string) string {
	half := len(data) / 2
	var b strings.Builder
	b.WriteString("<html><body><p>Lounges</p>")
	for _, part := range []string{data[:half], data[half:]} {
		text, _ := json.Marshal(part)
		fmt.Fprintf(&b, "<script>self.__next_f.push([1,%s])</script>", text)
	}
	return b.String() + "</body></html>"
}

func countryBody(entries string) string { return scripted(`24:["$",{"airports":[` + entries + `]}]`) }

const (
	hel = `{"name":"Made Up","iata":"HEL","airportSlug":"made-up","countrySlug":"finland","type":"AIRPORT"}`
	day = `[{"startTime":"05:00","endTime":"09:00"},{"startTime":"13:00","endTime":"18:00"}]`
)

var helPage = scripted(`{"airportData":{"code":"HEL","categories":[
 {"key":"LOUNGE","items":[
  {"name":"North \"Quiet\" Lounge","terminalName":"Terminal 9","openHours":"05:00 - 09:00","accessTimes":{"accessHours":{
   "monday":` + day + `,"tuesday":` + day + `,"wednesday":` + day + `,"thursday":` + day + `,"friday":` + day + `,"saturday":` + day + `,"sunday":[{"startTime":"10:00","endTime":"12:00"}]}}},
  {"name":"South Lounge","terminalName":"Terminal 8","openHours":"06:00 - 23:59","accessTimes":{}}]},
 {"key":"UNWIND","items":[{"name":"A Spa"}]}]}}`)

// site answers with the given pages and counts what was asked.
func site(t *testing.T, pages map[string]string) (*directory, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		body, ok := pages[r.URL.Path]
		switch {
		case !ok:
			w.WriteHeader(http.StatusForbidden)
		case body == "gone":
			w.WriteHeader(http.StatusNotFound)
		case strings.HasPrefix(body, "->"):
			http.Redirect(w, r, body[2:], http.StatusFound)
		default:
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(srv.Close)
	return newDirectory(srv.URL), &asked
}

func TestSearchReadsTheAirportsPage(t *testing.T) {
	d, asked := site(t, map[string]string{finland: countryBody(hel), finland + "/made-up": helPage})
	got, err := d.search(context.Background(), "HEL")
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != 2 || got.OtherPlaces != 1 || got.ReadAt.IsZero() || !strings.HasSuffix(got.Source, finland+"/made-up") {
		t.Errorf("result %+v", got)
	}
	north, south := got.Lounges[0], got.Lounges[1]
	if north.Name != `North "Quiet" Lounge` || north.Terminal != "Terminal 9" || north.Airport != "HEL" || !slices.Equal(north.Cards, []string{PriorityPass}) {
		t.Errorf("lounge %+v", north)
	}
	if want := "Mon-Sat 05:00-09:00 and 13:00-18:00, Sun 10:00-12:00"; north.OpenHours != want {
		t.Errorf("hours %q, want %q", north.OpenHours, want)
	}
	if south.OpenHours != "06:00 - 23:59" {
		t.Errorf("hours without a table: %q", south.OpenHours)
	}

	// The next answer comes from memory, and what a caller did to the first
	// one does not show in it. After a day the pages are read again.
	AnnotateAccess(got, []string{"PP"})
	again, err := d.search(context.Background(), "HEL")
	if err != nil || again.Lounges[0].AccessibleWith != nil || len(*asked) != 2 {
		t.Errorf("second search: %+v, %v, asked %v", again, err, *asked)
	}
	d.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if _, err := d.search(context.Background(), "HEL"); err != nil || len(*asked) != 4 {
		t.Errorf("a day later: %v, asked %v", err, *asked)
	}
}

// No lounge is a fact only when a page said so.
func TestSearchKeepsNoneApartFromUnknown(t *testing.T) {
	other := `{"iata":"RVN","airportSlug":"rvn","countrySlug":"finland"}`
	empty := scripted(`"airportData":{"code":"HEL","categories":[{"key":"UNWIND","items":[{"name":"A Spa"}]}]}`)
	for name, tc := range map[string]struct {
		country, airport string
		known            bool
	}{
		"not listed in the country": {countryBody(other), "", true},
		"only a spa":                {countryBody(hel), empty, true},
		"no airport at all":         {countryBody(""), "", false},
		"an entry without a code":   {countryBody(other + `,{"airportSlug":"x","countrySlug":"finland"}`), "", false},
		"a page name with a path":   {countryBody(`{"iata":"HEL","airportSlug":"../../api","countrySlug":"finland"}`), "", false},
		"another country's list":    {countryBody(`{"iata":"ARN","airportSlug":"arn","countrySlug":"sweden"}`), "", false},
		"lounges renamed":           {countryBody(hel), strings.Replace(helPage, "LOUNGE", "CLUB", 1), false},
		"a section without a name":  {countryBody(hel), strings.Replace(helPage, "UNWIND", "", 1), false},
		"no such page":              {countryBody(hel), "gone", false},
		"no list":                   {"<html>Maintenance</html>", "", false},
		"another airport's page":    {countryBody(hel), strings.Replace(helPage, "HEL", "OUL", 1), false},
		"no categories":             {countryBody(hel), scripted(`"airportData":{"code":"HEL"}`), false},
		"a category without items":  {countryBody(hel), scripted(`"airportData":{"code":"HEL","categories":[{"key":"LOUNGE"}]}`), false},
		"an item without a name":    {countryBody(hel), scripted(`"airportData":{"code":"HEL","categories":[{"key":"LOUNGE","items":[{}]}]}`), false},
		"too large":                 {countryBody(hel), helPage + strings.Repeat(" ", maxPageBytes), false},
		"refused":                   {countryBody(hel), "", false},
	} {
		t.Run(name, func(t *testing.T) {
			pages := map[string]string{finland: tc.country}
			if tc.airport != "" {
				pages[finland+"/made-up"] = tc.airport
			}
			d, asked := site(t, pages)
			got, err := d.search(context.Background(), "HEL")
			if tc.known {
				if err != nil || got.Count != 0 || !got.Success {
					t.Fatalf("%+v, %v; want a read page with no lounge", got, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), d.site+finland) {
				t.Fatalf("%+v, %v; want an error with the page's address", got, err)
			}
			before := len(*asked)
			if _, err := d.search(context.Background(), "HEL"); err == nil || len(*asked) != before {
				t.Errorf("asked again right after a failure: %v, %v", *asked, err)
			}
		})
	}
}

func TestSearchNeverLeavesTheLoungePages(t *testing.T) {
	for _, target := range []string{"/api/lounges", "/en-GB/blog", "/en-GB/lounges/../../api", "/en-GB/lounges/%2e%2e/%2e%2e/api", "http://127.0.0.1:1/en-GB/lounges/finland"} {
		d, asked := site(t, map[string]string{finland: "->" + target})
		if _, err := d.search(context.Background(), "HEL"); err == nil || !slices.Equal(*asked, []string{finland}) {
			t.Errorf("redirect to %s: %v, asked %v", target, err, *asked)
		}
	}
	d, _ := site(t, map[string]string{finland: "->/en-GB/lounges/suomi", "/en-GB/lounges/suomi": countryBody(`{"iata":"OUL","airportSlug":"oulu","countrySlug":"finland"}`)})
	if _, err := d.search(context.Background(), "HEL"); err != nil {
		t.Errorf("a redirect inside the lounge pages: %v", err)
	}
}

// One refusal is enough: other airports are not asked for either, until later.
func TestRefusalPausesTheSite(t *testing.T) {
	d, asked := site(t, nil)
	_, first := d.search(context.Background(), "HEL")
	_, second := d.search(context.Background(), "CDG")
	if first == nil || second == nil || len(*asked) != 1 {
		t.Fatalf("%v, %v, asked %v", first, second, *asked)
	}
	if !strings.Contains(second.Error(), "/lounges/france") {
		t.Errorf("the second answer links to another page: %v", second)
	}
	d.now = func() time.Time { return time.Now().Add(11 * time.Minute) }
	_, _ = d.search(context.Background(), "CDG")
	if len(*asked) != 2 {
		t.Errorf("not asked again after the pause: %v", *asked)
	}
}

// A missing page says nothing about the pages of other airports.
func TestMissingPageDoesNotPauseTheSite(t *testing.T) {
	d, asked := site(t, map[string]string{finland: "gone"})
	_, _ = d.search(context.Background(), "HEL")
	_, _ = d.search(context.Background(), "CDG")
	if len(*asked) != 2 {
		t.Errorf("asked %v, want both countries", *asked)
	}
}

// A search whose time is up does not wait for another one's page.
func TestWaitingCallerCanGiveUp(t *testing.T) {
	d, asked := site(t, nil)
	d.turn <- struct{}{} // another search is loading a page
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := d.search(ctx, "HEL"); !errors.Is(err, context.DeadlineExceeded) || len(*asked) != 0 {
		t.Errorf("%v, asked %v", err, *asked)
	}
}

func TestCallerGivingUpIsNotARefusal(t *testing.T) {
	d, asked := site(t, map[string]string{finland: countryBody(hel), finland + "/made-up": helPage})
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.search(gone, "HEL"); err == nil {
		t.Fatal("want an error")
	}
	if _, err := d.search(context.Background(), "HEL"); err != nil || len(*asked) != 2 {
		t.Errorf("after a cancelled search: %v, asked %v", err, *asked)
	}
	for range 50 { // a page already read answers without a request, always
		if _, err := d.search(gone, "HEL"); err != nil {
			t.Fatalf("a kept page, for a caller out of time: %v", err)
		}
	}
}

func TestUnknownCountryIsNotANo(t *testing.T) {
	d, asked := site(t, nil)
	for _, code := range []string{"KEF", "TOS"} {
		if _, ok := countryPages["IS"]; !ok {
			t.Fatal("Iceland has a page")
		}
		_, _ = d.search(context.Background(), code)
	}
	if _, err := d.search(context.Background(), "QQX"); err == nil || !strings.Contains(err.Error(), "no Priority Pass page") {
		t.Errorf("unknown airport: %v", err)
	}
	if len(*asked) != 1 {
		t.Errorf("asked %v", *asked)
	}
}

func TestSearchLoungesRefusesWhatIsNoCode(t *testing.T) {
	for _, code := range []string{"", "HE", "HELS", "H3L"} {
		if _, err := SearchLounges(context.Background(), code); err == nil {
			t.Errorf("%q was accepted", code)
		}
	}
}

func TestIsPriorityPass(t *testing.T) {
	for card, want := range map[string]bool{
		"PP": true, "Priority Pass": true, " priority  pass ": true, "PriorityPass": true,
		"": false, "LoungeKey": false, "Oneworld Emerald": false, "Priority Pass Select Dining": false,
	} {
		if IsPriorityPass(card) != want {
			t.Errorf("IsPriorityPass(%q) = %v", card, !want)
		}
	}
}

// LNG.1: ten airports as the site lists them today. The names go to the log,
// for a comparison by eye with the page.
func TestLiveTenAirports(t *testing.T) {
	if os.Getenv("TRVL_TEST_LIVE_INTEGRATIONS") != "1" {
		t.Skip("set TRVL_TEST_LIVE_INTEGRATIONS=1")
	}
	for _, code := range []string{"HEL", "CDG", "AMS", "LHR", "JFK", "SIN", "DXB", "GRU", "NRT", "JNB"} {
		got, err := SearchLounges(context.Background(), code)
		if err != nil || got.Count == 0 {
			t.Errorf("%s: %+v, %v", code, got, err)
			continue
		}
		t.Logf("%s %s, %d other places", code, got.Source, got.OtherPlaces)
		for _, l := range got.Lounges {
			t.Logf("  %s | %s | %s", l.Name, l.Terminal, l.OpenHours)
		}
		time.Sleep(2 * time.Second)
	}
}
