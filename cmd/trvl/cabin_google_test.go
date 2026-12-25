package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// cabinDesk sells every cabin at 100 times its class through Kiwi, and at
// google[class] through Google when the search may ask it.
type cabinDesk struct {
	mu     sync.Mutex
	google map[models.CabinClass]float64
	down   models.CabinClass // a cabin Google refuses; 0 for none
	asked  []models.CabinClass
	after  func()
}

func (d *cabinDesk) sell(ctx context.Context, from, to, day string, o flights.SearchOptions) (*models.FlightSearchResult, error) {
	kiwi := models.FlightResult{Price: float64(o.CabinClass) * 100, Currency: "EUR", Provider: "kiwi"}
	res := &models.FlightSearchResult{Success: true, Flights: []models.FlightResult{kiwi}}
	st := models.ProviderStatus{ID: "google_flights", Name: "Google Flights", Status: models.StatusSkipped}
	if googleLetOut(ctx, from, to, day, o) {
		d.mu.Lock()
		d.asked = append(d.asked, o.CabinClass)
		d.mu.Unlock()
		st.Status = models.StatusOK
		if o.CabinClass == d.down {
			st.Status, st.Error, st.Reason = models.StatusRateLimited, "bot check", models.ReasonBlocked
		} else if p := d.google[o.CabinClass]; p > 0 && p < kiwi.Price {
			kiwi.Price, kiwi.Provider = p, "google_flights"
			res.Flights = []models.FlightResult{kiwi}
		}
		if d.after != nil {
			d.after()
		}
	}
	res.ProviderStatuses = []models.ProviderStatus{st}
	return res, nil
}

func compareCabins(t *testing.T, ctx context.Context, d *cabinDesk, terminal bool, format string) string {
	t.Helper()
	real := stdoutIsTerminal
	t.Cleanup(func() { stdoutIsTerminal = real })
	stdoutIsTerminal = func() bool { return terminal }
	return captureStdout(t, func() {
		if err := runCabinComparison(ctx, []string{"HEL"}, []string{"NRT"}, "2027-06-15", flights.SearchOptions{SearchOverride: d.sell}, format); err != nil {
			t.Error(err)
		}
	})
}

// eurPrice is how the cabin table shows a fare.
func eurPrice(p int) string { return fmt.Sprintf("EUR %d", p) }

func TestCabinsOnATerminalAreAskedOnGoogleOneByOne(t *testing.T) {
	d := &cabinDesk{google: map[models.CabinClass]float64{models.Business: 250, models.First: 900}}
	out := compareCabins(t, t.Context(), d, true, "table")
	if want := []models.CabinClass{models.Economy, models.PremiumEconomy, models.Business, models.First}; !slices.Equal(d.asked, want) {
		t.Fatalf("Google was asked for cabins %v, want %v", d.asked, want)
	}
	first, second, found := strings.Cut(out, "Asking Google Flights for 3 more cabins")
	if !found || !strings.Contains(first, eurPrice(300)) {
		t.Fatalf("the first answer must be shown before the wait:\n%s", out)
	}
	// Business is cheaper on Google; first class is not and keeps its fare.
	if !strings.Contains(second, eurPrice(250)) || !strings.Contains(second, eurPrice(400)) || strings.Contains(second, eurPrice(900)) {
		t.Errorf("updated table:\n%s", second)
	}
}

func TestCabinsStopAtAGoogleRefusal(t *testing.T) {
	d := &cabinDesk{down: models.PremiumEconomy, google: map[models.CabinClass]float64{models.Business: 250}}
	out := compareCabins(t, t.Context(), d, true, "table")
	if len(d.asked) != 2 {
		t.Errorf("Google was asked for %v; want nothing after the refusal", d.asked)
	}
	if _, second, _ := strings.Cut(out, "Asking Google"); !strings.Contains(second, eurPrice(200)) || !strings.Contains(second, "Premium Economy): ") {
		t.Errorf("the fare must stay and the refusal be named:\n%s", second)
	}
}

func TestCabinsAreNotAskedAfterARefusedFirstCabin(t *testing.T) {
	d := &cabinDesk{down: models.Economy}
	if out := compareCabins(t, t.Context(), d, true, "table"); len(d.asked) != 1 || strings.Contains(out, "Asking Google") {
		t.Errorf("asked %v after a refused first cabin:\n%s", d.asked, out)
	}
}

func TestCabinsToAScriptAskGoogleOnce(t *testing.T) {
	for _, c := range []struct {
		terminal bool
		format   string
	}{{false, "table"}, {true, "json"}, {false, "json"}} {
		d := &cabinDesk{}
		if compareCabins(t, t.Context(), d, c.terminal, c.format); len(d.asked) != 1 {
			t.Errorf("terminal %v, format %s: Google was asked for %v, want economy only", c.terminal, c.format, d.asked)
		}
	}
}

func TestCabinsKeepTheirFaresWhenInterrupted(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	d := &cabinDesk{google: map[models.CabinClass]float64{models.PremiumEconomy: 150, models.Business: 250}}
	d.after = func() {
		if len(d.asked) == 3 {
			stop()
		}
	}
	out := compareCabins(t, ctx, d, true, "table")
	_, second, _ := strings.Cut(out, "Asking Google")
	if len(d.asked) != 3 || !strings.Contains(second, eurPrice(150)) || !strings.Contains(second, eurPrice(300)) {
		t.Errorf("asked %v; want premium's new fare, business as before and first not asked:\n%s", d.asked, second)
	}
}
