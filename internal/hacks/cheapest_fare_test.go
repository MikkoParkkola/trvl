package hacks

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// --- cheapestFlightInfo helper ---

func TestCheapestFlightInfo_nil(t *testing.T) {
	price, cur, airline, _ := cheapestFlightInfo(nil, nil)
	if price != 0 || cur != "" || airline != "" {
		t.Errorf("expected zeros for nil result, got price=%v cur=%q airline=%q", price, cur, airline)
	}
}

func TestCheapestFlightInfo_error(t *testing.T) {
	price, _, _, _ := cheapestFlightInfo(nil, context.DeadlineExceeded)
	if price != 0 {
		t.Errorf("expected 0 price on error, got %v", price)
	}
}

func TestCheapestFlightInfo_unsuccessful(t *testing.T) {
	price, _, _, _ := cheapestFlightInfo(&models.FlightSearchResult{Success: false}, nil)
	if price != 0 {
		t.Errorf("expected 0 price for unsuccessful result, got %v", price)
	}
}

func TestCheapestFlightInfo_emptyFlights(t *testing.T) {
	price, _, _, _ := cheapestFlightInfo(&models.FlightSearchResult{
		Success: true,
		Flights: []models.FlightResult{},
	}, nil)
	if price != 0 {
		t.Errorf("expected 0 price for empty flights, got %v", price)
	}
}

func TestCheapestFlightInfo_singleFlight(t *testing.T) {
	price, cur, airline, _ := cheapestFlightInfo(&models.FlightSearchResult{
		Success: true,
		Flights: []models.FlightResult{
			{
				Price:    199.50,
				Currency: "EUR",
				Legs:     []models.FlightLeg{{Airline: "Finnair", AirlineCode: "AY"}},
			},
		},
	}, nil)
	if price != 199.50 {
		t.Errorf("expected 199.50, got %v", price)
	}
	if cur != "EUR" {
		t.Errorf("expected EUR, got %q", cur)
	}
	if airline != "Finnair" {
		t.Errorf("expected Finnair, got %q", airline)
	}
}

func TestCheapestFlightInfo_picksCheapest(t *testing.T) {
	price, _, airline, _ := cheapestFlightInfo(&models.FlightSearchResult{
		Success: true,
		Flights: []models.FlightResult{
			{Price: 300, Currency: "EUR", Legs: []models.FlightLeg{{Airline: "Lufthansa"}}},
			{Price: 150, Currency: "EUR", Legs: []models.FlightLeg{{Airline: "Ryanair"}}},
			{Price: 250, Currency: "EUR", Legs: []models.FlightLeg{{Airline: "Finnair"}}},
		},
	}, nil)
	if price != 150 {
		t.Errorf("expected 150, got %v", price)
	}
	if airline != "Ryanair" {
		t.Errorf("expected Ryanair, got %q", airline)
	}
}

func TestCheapestFlightInfo_skipsZeroPrice(t *testing.T) {
	price, _, _, _ := cheapestFlightInfo(&models.FlightSearchResult{
		Success: true,
		Flights: []models.FlightResult{
			{Price: 0, Currency: "EUR"},
			{Price: 200, Currency: "EUR", Legs: []models.FlightLeg{{Airline: "SAS"}}},
		},
	}, nil)
	if price != 200 {
		t.Errorf("expected 200, got %v", price)
	}
}

func TestCheapestFlightInfo_allZero(t *testing.T) {
	price, _, _, _ := cheapestFlightInfo(&models.FlightSearchResult{
		Success: true,
		Flights: []models.FlightResult{
			{Price: 0},
			{Price: 0},
		},
	}, nil)
	if price != 0 {
		t.Errorf("expected 0 for all-zero prices, got %v", price)
	}
}

func TestCheapestFlightInfo_noLegs(t *testing.T) {
	_, _, airline, _ := cheapestFlightInfo(&models.FlightSearchResult{
		Success: true,
		Flights: []models.FlightResult{
			{Price: 100, Currency: "EUR", Legs: nil},
		},
	}, nil)
	if airline != "" {
		t.Errorf("expected empty airline for no legs, got %q", airline)
	}
}

func TestCheapestFlightInfo_fallbackToAirlineCode(t *testing.T) {
	_, _, airline, _ := cheapestFlightInfo(&models.FlightSearchResult{
		Success: true,
		Flights: []models.FlightResult{
			{Price: 100, Currency: "EUR", Legs: []models.FlightLeg{{Airline: "", AirlineCode: "AY"}}},
		},
	}, nil)
	if airline != "AY" {
		t.Errorf("expected AY as fallback, got %q", airline)
	}
}

// --- cheapestFlightPriceInTarget: currency honesty (display-currency conversion) ---

// TestCheapestFlightPriceInTarget_eurTargetPassthrough covers currency
// honesty case (a): an EUR target with an EUR-denominated flight passes
// through labelled EUR (identity conversion).
func TestCheapestFlightPriceInTarget_eurTargetPassthrough(t *testing.T) {
	result := &models.FlightSearchResult{
		Success: true,
		Flights: []models.FlightResult{{Price: 200, Currency: "EUR"}},
	}
	price, ok := cheapestFlightPriceInTarget(context.Background(), result, "EUR")
	if !ok {
		t.Fatalf("expected ok=true for EUR->EUR conversion")
	}
	if price != 200 {
		t.Errorf("expected price=200, got %v", price)
	}
}

// TestCheapestFlightPriceInTarget_nonEURTargetSuppressedWhenInconvertible
// covers case (b): a non-EUR target with no usable rate table must suppress
// (ok=false) rather than return an unconverted or mislabelled figure.
// Placeholder currency codes (ZZZ/ZZY) are used by convention since they
// appear in no real exchange-rate table, and the context is cancelled so no
// live FX fetch can populate the cache either.
func TestCheapestFlightPriceInTarget_nonEURTargetSuppressedWhenInconvertible(t *testing.T) {
	result := &models.FlightSearchResult{
		Success: true,
		Flights: []models.FlightResult{{Price: 200, Currency: "ZZZ"}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	price, ok := cheapestFlightPriceInTarget(ctx, result, "ZZY")
	if ok {
		t.Errorf("expected ok=false when inconvertible to target, got price=%v", price)
	}
	if price != 0 {
		t.Errorf("expected price=0 when suppressed, got %v", price)
	}
}

// TestCheapestFlightPriceInTarget_errorOrEmptyIsSuppressed covers the
// pass-through error/empty-result cases (mirrors cheapestFlightInfo's own
// zero-value contract): callers must treat these as suppression, not as a
// false "0-priced" hack.
func TestCheapestFlightPriceInTarget_errorOrEmptyIsSuppressed(t *testing.T) {
	if _, ok := cheapestFlightPriceInTarget(context.Background(), nil, "EUR"); ok {
		t.Errorf("expected ok=false without a result")
	}
	if _, ok := cheapestFlightPriceInTarget(context.Background(), &models.FlightSearchResult{Success: false}, "EUR"); ok {
		t.Errorf("expected ok=false on unsuccessful result")
	}
}
