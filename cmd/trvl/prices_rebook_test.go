package main

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/hotelarb"
	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestPricesHoldCmdPersistsActiveHold(t *testing.T) {
	tmp := t.TempDir()
	setTestHome(t, tmp)

	cmd := pricesHoldCmd()
	cmd.SetArgs([]string{
		"/g/testhotel",
		"--name", "Test Hotel",
		"--checkin", "2026-07-01",
		"--checkout", "2026-07-03",
		"--price", "420",
		"--currency", "EUR",
		"--refundable",
	})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("prices hold: %v", err)
	}

	store, err := hotelarb.DefaultHoldStore()
	if err != nil {
		t.Fatalf("DefaultHoldStore: %v", err)
	}
	holds, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(holds) != 1 {
		t.Fatalf("holds = %d, want 1", len(holds))
	}
	if holds[0].HotelName != "Test Hotel" {
		t.Fatalf("HotelName = %q, want Test Hotel", holds[0].HotelName)
	}
}

func TestPricesRebookCmdWithManualCurrentPriceUpdatesHold(t *testing.T) {
	tmp := t.TempDir()
	setTestHome(t, tmp)
	origFormat := format
	format = "table"
	t.Cleanup(func() { format = origFormat })

	store, err := hotelarb.DefaultHoldStore()
	if err != nil {
		t.Fatalf("DefaultHoldStore: %v", err)
	}
	if _, err := store.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	id, err := store.Add(hotelarb.Hold{
		HotelID:       "/g/testhotel",
		HotelName:     "Test Hotel",
		CheckIn:       "2026-07-01",
		CheckOut:      "2026-07-03",
		OriginalPrice: 420,
		Currency:      "EUR",
		Refundable:    true,
	})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}

	cmd := pricesRebookCmd()
	cmd.SetArgs([]string{id, "--current-price", "300", "--currency", "EUR", "--provider", "manual", "--min-savings", "10"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("prices rebook: %v", err)
	}

	if _, err := store.Load(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	updated, ok := store.Get(id)
	if !ok {
		t.Fatal("hold missing after rebook check")
	}
	if updated.LastSeenPrice != 300 {
		t.Fatalf("LastSeenPrice = %.0f, want 300", updated.LastSeenPrice)
	}
	if updated.LastSeenAt.IsZero() {
		t.Fatal("LastSeenAt should be set")
	}
}

// A hold is saved with the price of the whole stay, while providers mostly
// answer per night: 100 a night for three nights is no saving on a 300 stay.
func TestCheapestStay_ComparesWholeStays(t *testing.T) {
	nightly := models.ProviderPrice{Provider: "nightly", NightlyPrice: 100, Price: 100, Currency: "EUR"}
	total := models.ProviderPrice{Provider: "total", NightlyPrice: 95, TotalPrice: 290, Price: 95, Currency: "EUR"}
	dear := models.ProviderPrice{Provider: "dear", NightlyPrice: 90, TotalPrice: 330, Currency: "EUR"}
	dollars := models.ProviderPrice{Provider: "dollars", TotalPrice: 100, Currency: "USD"}
	hold := hotelarb.Hold{CheckIn: "2027-02-10", CheckOut: "2027-02-13", Currency: "EUR"}
	bare := models.ProviderPrice{Provider: "bare", Price: 80, Currency: "EUR"}
	for _, tt := range []struct {
		name      string
		providers []models.ProviderPrice
		want      float64
		from      string
	}{
		{"nightly price times the nights", []models.ProviderPrice{nightly}, 300, "nightly"},
		{"a stated total wins over the nightly price", []models.ProviderPrice{nightly, total}, 290, "total"},
		{"a low nightly price with a high total loses", []models.ProviderPrice{dear, nightly}, 300, "nightly"},
		{"another currency is left out", []models.ProviderPrice{dollars, nightly}, 300, "nightly"},
		{"a price without a unit is left out", []models.ProviderPrice{bare, nightly}, 300, "nightly"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := cheapestStay(tt.providers, hold)
			if !ok || got.Price != tt.want || got.Provider != tt.from || got.Currency != "EUR" {
				t.Errorf("got %+v (%v), want %.0f EUR from %s", got, ok, tt.want, tt.from)
			}
		})
	}
	if got, ok := cheapestStay([]models.ProviderPrice{bare}, hold); ok {
		t.Errorf("a price without a unit was compared: %+v", got)
	}
}

// A price in another currency is refused and leaves the saved hold alone.
func TestPricesRebookCmd_RefusesAnotherCurrency(t *testing.T) {
	setTestHome(t, t.TempDir())
	store, err := hotelarb.DefaultHoldStore()
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Add(hotelarb.Hold{
		HotelID: "/g/testhotel", HotelName: "Test Hotel", CheckIn: "2027-02-10", CheckOut: "2027-02-13",
		OriginalPrice: 420, Currency: "EUR", Refundable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := pricesRebookCmd()
	cmd.SetArgs([]string{id, "--current-price", "300", "--currency", "USD"})
	if err := cmd.Execute(); err == nil {
		t.Error("a USD price was compared with a EUR hold")
	}
	if _, err := store.Load(); err != nil {
		t.Fatal(err)
	}
	if h, _ := store.Get(id); h.LastSeenPrice != 420 {
		t.Errorf("LastSeenPrice = %v after a refused price, want the saved 420", h.LastSeenPrice)
	}
}
