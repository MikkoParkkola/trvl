package hotels

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11348: a hotel list must not show a price that is a data error (the
// Barcelona capture ranked a 17,033,665 EUR row first). The ceiling targets
// data errors, not luxury: real suites above 10,000 EUR a night exist.

func priced(name string, price float64) models.HotelResult {
	return models.HotelResult{Name: name, HotelID: name, Price: price, Currency: "EUR"}
}

func rowNames(in []models.HotelResult) []string {
	var out []string
	for _, h := range in {
		out = append(out, h.Name)
	}
	return out
}

func TestDropImplausiblePrices_Boundary(t *testing.T) {
	in := []models.HotelResult{
		priced("casa-gracia", 61),
		priced("suite", 12000), // real luxury suites above 10,000 stay
		priced("at-ceiling", MaxPlausibleNightlyPrice),
		priced("over-ceiling", MaxPlausibleNightlyPrice+1),
		priced("negative", -5),
	}
	kept, dropped := dropImplausiblePrices(in)
	if dropped != 2 {
		t.Fatalf("dropped = %d, want 2 (over-ceiling and negative)", dropped)
	}
	if got := strings.Join(rowNames(kept), ","); got != "casa-gracia,suite,at-ceiling" {
		t.Fatalf("kept = %s", got)
	}
}

func TestDropImplausiblePrices_ReadsComparablePrice(t *testing.T) {
	// A row in a weak currency is judged by its converted price.
	h := priced("yen-hotel", 20_000_000)
	h.Currency = "JPY"
	h.ComparablePrice = 120_000 // EUR-equivalent still absurd? no: over the ceiling
	if _, dropped := dropImplausiblePrices([]models.HotelResult{h}); dropped != 1 {
		t.Fatalf("converted price over ceiling must drop, dropped = %d", dropped)
	}
	h.ComparablePrice = 9_000
	if kept, dropped := dropImplausiblePrices([]models.HotelResult{h}); dropped != 0 || len(kept) != 1 {
		t.Fatalf("converted price under ceiling must stay, dropped = %d", dropped)
	}
}

// The three spotahome rows from the Barcelona capture, ahead of a real hotel.
func TestBarcelonaCaptureRows(t *testing.T) {
	rows := []models.HotelResult{
		monthlyRow("spotahome", 1550),
		monthlyRow("spotahome", 1950),
		monthlyRow("spotahome", 17033665),
		priced("Casa Gràcia", 61),
	}
	for i := range rows[:3] {
		rows[i].HotelID = []string{"a", "b", "c"}[i]
	}

	// Three nights: the rentals are left out as monthly, only the hotel stays.
	kept, monthly := applyStayTerm(rows, stayOpts(StayAuto, "2027-02-12", "2027-02-15"))
	kept, dropped := dropImplausiblePrices(kept)
	if monthly != 3 || dropped != 0 || len(kept) != 1 || kept[0].Name != "Casa Gràcia" {
		t.Fatalf("short stay: monthly=%d dropped=%d kept=%v", monthly, dropped, rowNames(kept))
	}

	// A month-long stay lists the rentals, but the 17M rent is a data error.
	kept, monthly = applyStayTerm(rows, stayOpts(StayAuto, "2027-02-12", "2027-03-14"))
	kept, dropped = dropImplausiblePrices(kept)
	if monthly != 0 || dropped != 1 || len(kept) != 3 {
		t.Fatalf("long stay: monthly=%d dropped=%d kept=%v", monthly, dropped, rowNames(kept))
	}
	for _, h := range kept {
		if h.Price > MaxPlausibleNightlyPrice {
			t.Fatalf("implausible row kept: %v", h.Price)
		}
	}
}

func TestImplausibleOmittedNote(t *testing.T) {
	if ImplausibleOmittedNote(0) != "" {
		t.Fatal("no note when nothing was dropped")
	}
	one := ImplausibleOmittedNote(1)
	two := ImplausibleOmittedNote(2)
	if !strings.Contains(one, "Left out 1 hotel") || !strings.Contains(two, "Left out 2 hotels") {
		t.Fatalf("note counts wrong: %q / %q", one, two)
	}
	if !strings.Contains(one, "price") {
		t.Fatalf("note must say why: %q", one)
	}
}
