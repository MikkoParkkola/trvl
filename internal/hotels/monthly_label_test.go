package hotels

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestMonthlyPriceLabel(t *testing.T) {
	prorated := monthlyRow("wunderflats", 1200)
	prorated.NightlyEquivalent = 39.45
	first := monthlyRow("spotahome", 800)
	first.PriceWarnings = []string{models.PriceWarningFirstMonthRent}
	for _, c := range []struct {
		h    models.HotelResult
		want string
		ok   bool
	}{
		{prorated, "1200 EUR/month (≈39/night)", true},
		{monthlyRow("uniplaces", 700), "700 EUR/month", true},
		{first, "800 EUR first month", true},
		{nightlyRow(), "", false},
	} {
		got, ok := MonthlyPriceLabel(c.h)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got %q %v, want %q %v", c.h.HotelID, got, ok, c.want, c.ok)
		}
	}
	if MonthlyRowsNote([]models.HotelResult{nightlyRow()}) != "" || MonthlyRowsNote([]models.HotelResult{prorated}) == "" {
		t.Fatal("the note appears only when a monthly rental is listed")
	}
}
