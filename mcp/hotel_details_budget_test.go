package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/hotels"
)

// End-to-end through the details handler: a per-night cap tiers the SHOWN rooms
// (the RoomType shadow list), orders within-budget first, and sets the hotel's
// human notice. Guards the shadowing bug a struct-only test misses.
func TestDetailsTiersShownRoomsByBudget(t *testing.T) {
	named := func(n string) func(*hotels.RoomType) { return func(r *hotels.RoomType) { r.Name = n } }

	// nights = 1 (budgetHotelArgs 2027-03-10 -> 03-11), so a stay total compares
	// directly to the per-night cap. allIn rooms are tax-inclusive totals in EUR.
	harbourInn(t, allIn("Quayside", 260, named("Pricey")), allIn("Lanternstay", 180, named("Cheap")))
	args := mergeArgs(budgetDetailArgs, map[string]any{"max_price": 200})
	_, structured, err := handleSearchHotelsWithDetails(context.Background(), args, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	inn := structured.(hotelDetailsSearchResponse).Hotels[0]
	if len(inn.RoomTypes) < 2 {
		t.Fatalf("want both rooms shown, got %d", len(inn.RoomTypes))
	}
	if inn.RoomTypes[0].BudgetStatus != "within" || inn.RoomTypes[0].Name != "Cheap" {
		t.Fatalf("within room must sort first: %q/%q", inn.RoomTypes[0].Name, inn.RoomTypes[0].BudgetStatus)
	}
	if inn.RoomTypes[1].BudgetStatus != "over" {
		t.Fatalf("second room status: %q", inn.RoomTypes[1].BudgetStatus)
	}
	if inn.BudgetNotice != "" {
		t.Fatalf("a within room means no notice, got %q", inn.BudgetNotice)
	}
	// budget_status must survive RoomType's custom MarshalJSON.
	raw, _ := json.Marshal(inn.RoomTypes[0])
	if !strings.Contains(string(raw), `"budget_status":"within"`) {
		t.Fatalf("budget_status missing from marshalled room: %s", raw)
	}
}

func TestDetailsNoneWithinBudgetNotice(t *testing.T) {
	named := func(n string) func(*hotels.RoomType) { return func(r *hotels.RoomType) { r.Name = n } }
	harbourInn(t, allIn("Quayside", 260, named("A")), allIn("Lanternstay", 300, named("B")))
	content, structured, err := handleSearchHotelsWithDetails(context.Background(),
		mergeArgs(budgetDetailArgs, map[string]any{"max_price": 200}), nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	inn := structured.(hotelDetailsSearchResponse).Hotels[0]
	if inn.BudgetNotice != "No room could be confirmed within your limit of 200 EUR/night." {
		t.Fatalf("notice: %q", inn.BudgetNotice)
	}
	if !strings.Contains(content[0].Text, "No room could be confirmed within your limit of 200 EUR/night.") {
		t.Fatalf("summary text missing the budget notice: %s", content[0].Text)
	}
}
