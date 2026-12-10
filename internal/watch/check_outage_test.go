package watch

import (
	"context"
	"errors"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A provider outage reaches the scheduler as a checker error. It must surface
// as an error and leave the watch untouched: no alert, no price recorded.
func TestCheckAll_CheckerOutageRaisesNoAlert(t *testing.T) {
	store := NewStore(t.TempDir())
	id, _, err := store.Add(Watch{Type: "flight", Origin: "HEL", Destination: "BCN", DepartDate: "2026-07-01", BelowPrice: 200, Currency: "EUR"})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if _, err := store.Mutate(id, func(w *Watch) { w.LastPrice = 300 }); err != nil {
		t.Fatalf("Mutate: %v", err)
	}

	outage := models.ErrRateLimited
	results := CheckAll(context.Background(), store, &mockChecker{err: outage})

	r := results[0]
	if !errors.Is(r.Error, outage) {
		t.Fatalf("Error = %v, want the outage", r.Error)
	}
	if r.BelowGoal || r.PriceDropAlert || r.PriceDrop != 0 || r.NewPrice != 0 {
		t.Errorf("outage must not signal a price: %+v", r)
	}
	if got := store.List()[0].LastPrice; got != 300 {
		t.Errorf("LastPrice = %v, want 300 unchanged", got)
	}
}
