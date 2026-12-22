package flights

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/flights/afklm"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488 PR 2: once Google Flights refuses (status 9 here), no further
// Google Flights request goes out until the window ends, from any caller on
// the client; the city lookup is not a Flights endpoint and keeps working.

const status9Body = ")]}'\n\n[[\"wrb.fr\",null,null,null,null,[9]],[\"di\",39]]"

// pageRefusalBody is the results-page form of a Google refusal (MIK-11488):
// ds:1 holds a typed ErrorResponse instead of flight rows.
const pageRefusalBody = `<html><script>AF_initDataCallback({key: 'ds:1', hash: '2', data:[13,[["type.googleapis.com/travel.frontend.flights.ErrorResponse",[1]]]], sideChannel: {}});</script></html>`

// countingGoogle answers the results page with a refusal, the calendar and
// grid RPCs with answer, and counts each path. shopping counts results-page
// fetches, which replaced GetShoppingResults (MIK-11488).
type countingGoogle struct {
	shopping, calendar, grid, city atomic.Int32
}

func (g *countingGoogle) server(t *testing.T, answer string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/travel/flights":
			g.shopping.Add(1)
			_, _ = w.Write([]byte(pageRefusalBody))
		case strings.Contains(r.URL.Path, "GetShoppingResults"):
			g.shopping.Add(1)
			_, _ = w.Write([]byte(answer))
		case strings.Contains(r.URL.Path, "GetCalendarGraph"):
			g.calendar.Add(1)
			_, _ = w.Write([]byte(answer))
		case strings.Contains(r.URL.Path, "GetCalendarGrid"):
			g.grid.Add(1)
			_, _ = w.Write([]byte(answer))
		default:
			g.city.Add(1)
			_, _ = w.Write([]byte(calendarCityBody))
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func noAFKLM() (*afklm.AFKLMProvider, error) { return nil, afklm.ErrNoCredential }

// T9, from the impl-g round-trip test idea: one round trip against a Google
// that refuses sends one request (the outbound page; the inbound page meets
// the pause); a second search on the same client sends none.
func TestRoundTripAsksGoogleOnceAfterAStatusNineRefusal(t *testing.T) {
	g := &countingGoogle{}
	client := batchexec.NewTestClient(g.server(t, status9Body).URL)
	opts := SearchOptions{ReturnDate: "2027-04-11", Adults: 2, ProviderTimeout: 3 * time.Second, afklmNewProvider: noAFKLM}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, _ = SearchFlightsWithClient(WithGoogleGrant(ctx), client, "MEL", "LST", "2027-04-08", opts)
	if got := g.shopping.Load(); got != 1 {
		t.Fatalf("Google Flights requests in one refused round trip = %d, want 1", got)
	}
	_, _ = SearchFlightsWithClient(WithGoogleGrant(ctx), client, "MEL", "LST", "2027-04-09", opts)
	if got := g.shopping.Load(); got != 1 {
		t.Fatalf("Google Flights requests after a second search = %d, want still 1", got)
	}
}

// refuseFlights arms the client's Flights window with one refused page search.
func refuseFlights(t *testing.T, client *batchexec.Client) {
	t.Helper()
	_, err := searchGoogleFlightsWithClient(context.Background(), client, "HEL", "BCN", "2027-03-01", SearchOptions{Adults: 1})
	if !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("arming search: err = %v, want a refusal", err)
	}
}

// T10: during a Flights window the calendar sends no calendar request, says
// Google Flights was not asked, and the city lookup still goes out.
func TestCalendarDuringFlightsWindow(t *testing.T) {
	batchexec.ResetCityCache()
	t.Cleanup(batchexec.ResetCityCache)
	g := &countingGoogle{}
	client := batchexec.NewTestClient(g.server(t, status9Body).URL)
	refuseFlights(t, client)
	noScan := func(context.Context, string, string, CalendarOptions) (*models.DateSearchResult, error) {
		t.Fatal("per-day scan started during a Flights window")
		return nil, nil
	}
	_, err := searchCalendarWithClient(context.Background(), client, "HEL", "BCN", CalendarOptions{FromDate: "2027-03-01", ToDate: "2027-03-05"}, noScan)
	if err == nil || !strings.Contains(err.Error(), "google flights not asked") {
		t.Fatalf("calendar err = %v, want google flights not asked", err)
	}
	if g.calendar.Load() != 0 {
		t.Fatalf("calendar requests = %d, want 0", g.calendar.Load())
	}
	if g.city.Load() == 0 {
		t.Fatal("city lookup was not sent: a Flights refusal must not stop it")
	}
}

// T14: the price grid reads a status-9 answer as blocked, not as a parse
// error; and during a Flights window a grid call says Google Flights was not
// asked.
func TestPriceGridStatusNineAndWindow(t *testing.T) {
	batchexec.ResetCityCache()
	t.Cleanup(batchexec.ResetCityCache)
	opts := GridOptions{DepartFrom: "2027-03-01", DepartTo: "2027-03-03"}

	g := &countingGoogle{}
	_, err := searchPriceGridWithClient(context.Background(), batchexec.NewTestClient(g.server(t, status9Body).URL), "HEL", "BCN", opts)
	if err == nil || !strings.Contains(err.Error(), "blocked the request (code 9)") || !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("grid status 9: err = %v, want blocked (code 9) wrapping ErrRateLimited", err)
	}

	g2 := &countingGoogle{}
	client := batchexec.NewTestClient(g2.server(t, status9Body).URL)
	refuseFlights(t, client)
	_, err = searchPriceGridWithClient(context.Background(), client, "HEL", "BCN", opts)
	if err == nil || !strings.Contains(err.Error(), "google flights not asked") || !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("grid during a Flights window: err = %v, want google flights not asked", err)
	}
	if g2.grid.Load() != 0 {
		t.Fatalf("grid requests during a Flights window = %d, want 0", g2.grid.Load())
	}
}
