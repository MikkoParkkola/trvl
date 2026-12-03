package ground

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

func readSwissFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "swiss_transport_zurich_geneva.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseSwissTransportConnections(t *testing.T) {
	routes, err := parseSwissTransportConnections(readSwissFixture(t), "Zurich", "Geneva")
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 4 {
		t.Fatalf("routes = %d, want 4", len(routes))
	}
	r := routes[0]
	if r.Provider != "swiss_transport" || r.Type != "train" {
		t.Errorf("provider/type = %q/%q", r.Provider, r.Type)
	}
	if r.Departure.Station != "Zürich HB" || r.Arrival.Station != "Genève" {
		t.Errorf("stations = %q -> %q", r.Departure.Station, r.Arrival.Station)
	}
	if r.Departure.City != "Zurich" || r.Arrival.City != "Geneva" {
		t.Errorf("cities = %q -> %q", r.Departure.City, r.Arrival.City)
	}
	// The source offset is kept, as the ÖBB provider now gives one too, so the
	// same train from both providers shares one identity key.
	if r.Departure.Time != "2026-12-17T08:04:00+01:00" || r.Arrival.Time != "2026-12-17T10:55:00+01:00" {
		t.Errorf("times = %q -> %q", r.Departure.Time, r.Arrival.Time)
	}
	if r.Duration != 171 || r.Transfers != 1 {
		t.Errorf("duration/transfers = %d/%d, want 171/1", r.Duration, r.Transfers)
	}
	if len(r.Legs) != 2 || r.Legs[0].Provider != "IC 512" || r.Legs[1].Provider != "IR 1812" {
		t.Errorf("legs = %+v", r.Legs)
	}
	if r.Price != 0 || r.BookingURL != "" {
		t.Errorf("price/url = %v/%q, want unpriced", r.Price, r.BookingURL)
	}
}

func TestSwissTransportTypeFromCategories(t *testing.T) {
	body := []byte(`{"connections":[{"from":{"station":{"name":"Zermatt"},"departure":"2026-12-17T08:00:00+0100"},
	"to":{"station":{"name":"Gornergrat"},"arrival":"2026-12-17T09:10:00+0100"},"duration":"00d01:10:00","transfers":1,
	"sections":[{"journey":{"category":"B","name":"012345"}},{"walk":{"duration":120}},{"journey":{"category":"R","name":"000042"}}]}]}`)
	routes, err := parseSwissTransportConnections(body, "Zermatt", "Gornergrat")
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 || routes[0].Type != "mixed" {
		t.Fatalf("routes = %+v, want one mixed route", routes)
	}
	if got := routes[0].Legs; len(got) != 2 || got[0].Type != "bus" || got[1].Type != "train" {
		t.Errorf("legs = %+v, want bus then train, walk dropped", got)
	}
}

func TestSwissTransportRouteTypeRules(t *testing.T) {
	leg := func(mode string) models.GroundLeg { return models.GroundLeg{Type: mode} }
	for _, c := range []struct {
		legs []models.GroundLeg
		want string
	}{
		{[]models.GroundLeg{leg("train"), leg("tram")}, "train"},
		{[]models.GroundLeg{leg("train"), leg("ferry")}, "train"},
		{[]models.GroundLeg{leg("train"), leg("walk"), leg("bus")}, "mixed"},
		{[]models.GroundLeg{leg("tram"), leg("ferry")}, "mixed"},
		{[]models.GroundLeg{leg("walk")}, ""},
	} {
		if got := swissTransportRouteType(c.legs); got != c.want {
			t.Errorf("%v: got %q, want %q", c.legs, got, c.want)
		}
	}
	walkOnly := []byte(`{"connections":[{"from":{"station":{"name":"A"},"departure":"2026-12-17T08:00:00+0100"},
	"to":{"station":{"name":"B"},"arrival":"2026-12-17T08:10:00+0100"},"duration":"00d00:10:00",
	"sections":[{"walk":{},"departure":{"station":{"name":"A"}},"arrival":{"station":{"name":"B"}}}]}]}`)
	if routes, _ := parseSwissTransportConnections(walkOnly, "A", "B"); len(routes) != 0 {
		t.Errorf("walk-only answer kept as %d routes", len(routes))
	}
}

// serveOebbZurichGeneva serves the ÖBB shop responses recorded for the same
// Zürich→Genève morning as the transport.opendata.ch fixture.
func serveOebbZurichGeneva(t *testing.T) {
	t.Helper()
	replies := map[string]string{
		"/api/domain/v1/anonymousToken": `{"access_token":"tok"}`,
		"/api/domain/v1/initUserData":   `{}`,
		"/api/hafas/v4/timetable":       loadGroundFixture(t, "oebb_shop_timetable_zurich_geneva_2026-12-17.json"),
		"/api/offer/v1/prices":          loadGroundFixture(t, "oebb_shop_prices_zurich_geneva_2026-12-17.json"),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, found := replies[r.URL.Path]
		if !found {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	prevClient, prevLimiter := oebbClient, oebbLimiter
	oebbLimiter = rate.NewLimiter(rate.Inf, 1)
	oebbClient = &http.Client{Transport: &redirectTransport{target: srv.URL}, Timeout: 5 * time.Second}
	t.Cleanup(func() {
		oebbClient, oebbLimiter = prevClient, prevLimiter
		srv.Close()
	})
}

// Real paired captures: every ÖBB-priced train and its timetable twin must
// collapse into one route carrying the fare and both sources.
func TestSwissTransportMergesWithRecordedOebbFares(t *testing.T) {
	serveOebbZurichGeneva(t)
	// Display currency CHF: the shop still quotes euros and must say so.
	oebb, err := SearchOebb(context.Background(), "Zurich", "Geneva", "2026-12-17", "CHF")
	if err != nil {
		t.Fatal(err)
	}
	swiss, err := parseSwissTransportConnections(readSwissFixture(t), "Zurich", "Geneva")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range oebb {
		if r.Currency != "EUR" {
			t.Errorf("oebb %s currency = %q, want EUR", r.Departure.Time, r.Currency)
		}
	}
	merged := models.ResolveGroundSources(append(oebb, swiss...))
	// 5 ÖBB rows (08:04-10:04) and 4 timetable rows (08:04-09:32) share 4 trains.
	if len(merged) != 5 {
		t.Fatalf("merged = %d routes, want 5", len(merged))
	}
	both := 0
	for _, r := range merged {
		if len(r.Sources) == 2 {
			both++
			if r.Price <= 0 {
				t.Errorf("%s merged without a fare", r.Departure.Time)
			}
		}
	}
	if both != 4 {
		t.Errorf("routes carrying both sources = %d, want 4", both)
	}
}

func withSwissTransportServer(t *testing.T, h http.Handler) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	orig := swissTransportClient
	swissTransportClient = &http.Client{Transport: &redirectTransport{target: srv.URL}, Timeout: 5 * time.Second}
	t.Cleanup(func() { swissTransportClient = orig })
}

func TestSearchSwissTransportUsesStationIDs(t *testing.T) {
	fixture := readSwissFixture(t)
	queries := make(chan [2]string, 1)
	withSwissTransportServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select { // never block the handler: extra requests fail the count check instead
		case queries <- [2]string{r.URL.Query().Get("from"), r.URL.Query().Get("to")}:
		default:
			t.Error("unexpected extra request")
		}
		_, _ = w.Write(fixture)
	}))
	routes, err := SearchSwissTransport(context.Background(), "Zurich", "Geneva", "2026-12-17")
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 4 {
		t.Errorf("routes = %d, want 4", len(routes))
	}
	if q := <-queries; q != [2]string{"8503000", "8501008"} {
		t.Errorf("query from/to = %q, want UIC ids", q)
	}
}

// The gate needs one Swiss endpoint; an unknown town on the other side is sent
// by name. A pair with no Swiss endpoint never reaches the opendata host.
func TestSwissTransportGate(t *testing.T) {
	var calls atomic.Int32
	fromSeen := make(chan string, 4)
	record := func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case fromSeen <- r.URL.Query().Get("from"):
		default:
			t.Error("unexpected extra request")
		}
		_, _ = w.Write([]byte(`{"connections":[]}`))
	}
	withSwissTransportServer(t, http.HandlerFunc(record))
	ctx := context.Background()
	day := "2026-12-17"

	if HasSwissTransportRoute("Oslo", "Bergen") {
		t.Error("Oslo→Bergen gated in")
	}
	_, gateErr := SearchSwissTransport(ctx, "Oslo", "Bergen", day)
	if !errors.Is(gateErr, models.ErrNotApplicable) {
		t.Errorf("gate error = %v; a Nordic pair is not applicable", gateErr)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("opendata host saw %d requests for a Nordic pair", n)
	}

	if !HasSwissTransportRoute("Wengen", "Bern") || !HasSwissTransportRoute("Milan", "Genève") {
		t.Error("pairs with one Swiss endpoint gated out")
	}
	_, villageErr := SearchSwissTransport(ctx, "Wengen", "Bern", day)
	if villageErr != nil {
		t.Fatalf("Wengen→Bern: %v", villageErr)
	}
	if from := <-fromSeen; from != "Wengen" {
		t.Errorf("from = %q; an unknown town must reach the API by name", from)
	}
}

// Live, opt-in: every Swiss entry in the ÖBB station table carries the UIC id
// and name transport.opendata.ch uses, so fares and timetables stay joinable.
func TestLiveSwissStationTableMatchesOpendata(t *testing.T) {
	if os.Getenv("TRVL_TEST_LIVE_INTEGRATIONS") != "1" {
		t.Skip("set TRVL_TEST_LIVE_INTEGRATIONS=1")
	}
	seen := map[string]bool{}
	for _, st := range oebbStations {
		if !strings.HasPrefix(st.ExtID, "85") || seen[st.ExtID] {
			continue
		}
		seen[st.ExtID] = true
		name, err := lookupSwissStationName(context.Background(), st.ExtID)
		if err != nil {
			testutil.SkipIfTransient(t, err)
			t.Fatalf("%s: %v", st.ExtID, err)
		}
		if name != st.Name {
			t.Errorf("%s: table name %q, transport.opendata.ch %q", st.ExtID, st.Name, name)
		}
	}
}
