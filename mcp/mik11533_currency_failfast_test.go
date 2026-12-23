package mcp

import (
	"reflect"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11533: what the flight search summary names, and what the reply carries,
// when some fares cannot be compared.

// The cheapest and nonstop picks are fares that have a price.
func TestMIK11533_SummaryPicksSkipAnUnpricedFirstRow(t *testing.T) {
	list := []models.FlightResult{
		{Price: 0, Currency: "EUR", Stops: 0},
		{Price: 120, Currency: "EUR", Stops: 1},
		{Price: 100, Currency: "EUR", Stops: 1},
	}
	cheapest, nonstop := flightSummaryPicks(list)
	if cheapest != 2 {
		t.Errorf("cheapest pick = %d, want 2 (the 100 EUR fare)", cheapest)
	}
	if nonstop != -1 {
		t.Errorf("nonstop pick = %d, want -1 (the only nonstop has no price)", nonstop)
	}
}

// A reply whose only fares have no rate says so in its summary, not "no
// flights found" alone.
func TestMIK11533_UnrankedOnlySummaryNamesTheFaresShownApart(t *testing.T) {
	result := &models.FlightSearchResult{
		Success:       true,
		TripType:      "one_way",
		UnrankedFares: []models.FlightResult{{Price: 90, Currency: "XYZ"}},
	}
	got := flightSummary(result, "HEL", "AMS")
	if !strings.Contains(got, "listed apart") || !strings.Contains(got, "No comparable fares") || strings.Contains(got, "No flights found") {
		t.Errorf("summary = %q, want \"No comparable fares\" and the XYZ fare listed apart, not \"No flights found\"", got)
	}
}

// The cheapest nonstop is a priced one, and a summary over ranked fares names
// the fares shown apart without counting them.
func TestMIK11533_NonstopPickIsPricedAndSummaryNamesUnrankedFares(t *testing.T) {
	list := []models.FlightResult{
		{Price: 0, Currency: "EUR", Stops: 0},
		{Price: 150, Currency: "EUR", Stops: 0},
		{Price: 120, Currency: "EUR", Stops: 1},
	}
	if cheapest, nonstop := flightSummaryPicks(list); cheapest != 2 || nonstop != 1 {
		t.Errorf("picks = %d, %d, want 2 (120 EUR) and 1 (the 150 EUR nonstop)", cheapest, nonstop)
	}
	result := &models.FlightSearchResult{
		Success:       true,
		Count:         3,
		TripType:      "one_way",
		Flights:       list,
		UnrankedFares: []models.FlightResult{{Price: 90, Currency: "XYZ"}, {Price: 80, Currency: "ABC"}},
	}
	got := flightSummary(result, "HEL", "AMS")
	for _, want := range []string{"Found 3 flights", "Cheapest: EUR120", "Nonstop options from EUR150", "2 fares", "listed apart"} {
		if !strings.Contains(got, want) {
			t.Errorf("summary = %q, want it to contain %q", got, want)
		}
	}
}

// With providers missing, a reply of only unranked fares still says the fares
// could not be compared, and adds the coverage note.
func TestMIK11533_IncompleteCoverageDoesNotHideUnrankedFares(t *testing.T) {
	result := &models.FlightSearchResult{
		Success:       true,
		TripType:      "one_way",
		UnrankedFares: []models.FlightResult{{Price: 90, Currency: "XYZ"}},
		Completeness:  models.ComputeCompleteness([]models.ProviderStatus{{ID: "kiwi", Name: "Kiwi", Status: models.StatusError, Error: "timeout"}}),
	}
	got := flightSummary(result, "HEL", "AMS")
	if !strings.Contains(got, "No comparable fares") || !strings.Contains(got, "listed apart") || strings.Contains(got, "No flights returned") {
		t.Errorf("summary = %q, want the unranked fares named, not \"No flights returned\"", got)
	}
}

// A price limit that alone left nothing is not "no flights found".
func TestMIK11533_SummaryNamesTheFaresAboveTheLimit(t *testing.T) {
	result := &models.FlightSearchResult{
		Success:    true,
		TripType:   "one_way",
		BudgetNote: "2 fares above the 105 EUR limit; the cheapest is 108 EUR",
	}
	got := flightSummary(result, "HEL", "AMS")
	if !strings.Contains(got, "No flights within the price limit") || !strings.Contains(got, "the cheapest is 108 EUR") || strings.Contains(got, "No flights found") {
		t.Errorf("summary = %q, want the limit named with the cheapest fare above it", got)
	}
}

// The summary says fares are listed apart and why, when none could be ranked.
func TestMIK11533_SummaryCarriesTheCurrencyNote(t *testing.T) {
	result := &models.FlightSearchResult{
		Success:       true,
		TripType:      "one_way",
		UnrankedFares: []models.FlightResult{{Price: 90, Currency: "USD"}},
		CurrencyNote:  "no exchange rate from USD to EUR: fares listed apart, not ranked",
	}
	got := flightSummary(result, "HEL", "AMS")
	if !strings.Contains(got, "1 fare") || !strings.Contains(got, "listed apart") || !strings.Contains(got, "no exchange rate from USD to EUR") {
		t.Errorf("summary = %q, want the fare listed apart and the reason", got)
	}
}

// With providers missing and no fare left by the price limit, the reply still
// names the limit.
func TestMIK11533_IncompleteCoverageStillNamesThePriceLimit(t *testing.T) {
	result := &models.FlightSearchResult{
		Success:      true,
		TripType:     "one_way",
		BudgetNote:   "2 fares above the 100 EUR limit; the cheapest is 150 EUR",
		Completeness: models.ComputeCompleteness([]models.ProviderStatus{{ID: "kiwi", Name: "Kiwi", Status: models.StatusError, Error: "timeout"}}),
	}
	got := flightSummary(result, "HEL", "AMS")
	if !strings.Contains(got, "No flights returned") || !strings.Contains(got, "2 fares above the 100 EUR limit") {
		t.Errorf("summary = %q, want the coverage note and the price limit", got)
	}
}

// The summary counts the fares the bounded list holds back.
func TestMIK11533_SummaryCountsTheFaresTheListHoldsBack(t *testing.T) {
	result := &models.FlightSearchResult{
		Success:         true,
		TripType:        "one_way",
		UnrankedFares:   []models.FlightResult{{Price: 90, Currency: "XYZ"}},
		UnrankedOmitted: 3,
	}
	got := flightSummary(result, "HEL", "AMS")
	if !strings.Contains(got, "3 more are not listed") {
		t.Errorf("summary = %q, want the 3 held-back fares counted", got)
	}
	if !strings.Contains(got, "not checked against the layover, lounge, connection or airline filters") {
		t.Errorf("summary = %q, want it to say the held-back fares were not checked against the reply's filters", got)
	}
	result.UnrankedFares = nil // the reply's filters removed every listed fare
	if got := flightSummary(result, "HEL", "AMS"); !strings.Contains(got, "3 ") || !strings.Contains(got, "not checked against the layover") {
		t.Errorf("summary = %q, want the 3 unchecked fares still named when none is listed", got)
	}
	if strings.Contains(got, "1 fares") || !strings.Contains(got, "1 fare with no currency") || !strings.Contains(got, " is listed apart") {
		t.Errorf("summary = %q, want the singular for the one fare shown", got)
	}
}

// A price limit that left no ranked fare is named even when fares remain apart.
func TestMIK11533_SummaryNamesTheBudgetWhenFaresAreListedApart(t *testing.T) {
	result := &models.FlightSearchResult{
		Success:       true,
		TripType:      "one_way",
		UnrankedFares: []models.FlightResult{{Price: 90, Currency: "XYZ"}},
		BudgetNote:    "2 fares above the 100 EUR limit; the cheapest is 150 EUR",
	}
	if got := flightSummary(result, "HEL", "AMS"); !strings.Contains(got, "2 fares above the 100 EUR limit") {
		t.Errorf("summary = %q, want the price limit named", got)
	}
}

// The structured reply carries the fares shown apart.
func TestMIK11533_ReplyCarriesTheUnrankedFares(t *testing.T) {
	field, ok := reflect.TypeOf(enrichedFlightSearchResult{}).FieldByName("UnrankedFares")
	if !ok {
		t.Fatal("enrichedFlightSearchResult has no UnrankedFares field")
	}
	if tag := field.Tag.Get("json"); !strings.HasPrefix(tag, "unranked_fares") {
		t.Errorf("json tag = %q, want unranked_fares", tag)
	}
}
