package mcp

import (
	"encoding/json"
	"testing"
)

// liveHotelRowBytes is the average marshalled hotel row measured live for
// Vienna on 2026-12-03 (#825), when 11 such rows fit the 50 KB budget.
const liveHotelRowBytes = 1812

// liveSizeHotelFixture returns n hotels whose rows marshal to about
// liveHotelRowBytes each.
func liveSizeHotelFixture(t *testing.T, n int) {
	t.Helper()
	base, err := json.Marshal(budgetHotel(0, 40, 7.0, 0))
	if err != nil {
		t.Fatal(err)
	}
	stubHotelSearch(t, budgetHotelFixture(n, liveHotelRowBytes-len(base)))
}

// A Vienna-sized hotel search shows at least twice the 11 rows that fit
// while every reply also carried a full JSON text copy (#825).
func TestReplyBudgetLiveSizeHotelsDoubleTheRows(t *testing.T) {
	liveSizeHotelFixture(t, 104)
	got := callGroundTool(t, "search_hotels", budgetHotelArgs)
	if got.isError {
		t.Fatalf("isError: %s", got.errText)
	}
	assertUnderPromise(t, got)
	body := replyBody(t, got)
	if shown := len(rowNames(body, "hotels", "name")); shown < 22 {
		t.Errorf("hotels shown = %d of 104, want at least 22 (twice the 11 of #825)", shown)
	}
	if got.assistant != structuredOnlyNote {
		t.Errorf("a cut reply should point at structuredContent instead of repeating it")
	}
}

// A reply that fits with the JSON copy keeps it, as the MCP spec asks.
func TestReplyBudgetSmallReplyKeepsJSONCopy(t *testing.T) {
	liveSizeHotelFixture(t, 5)
	got := callGroundTool(t, "search_hotels", budgetHotelArgs)
	if got.isError {
		t.Fatalf("isError: %s", got.errText)
	}
	if got.assistant == structuredOnlyNote {
		t.Fatalf("a reply that fits should keep the full JSON copy")
	}
	assertTextCopyMatches(t, got)
	if n := len(rowNames(replyBody(t, got), "hotels", "name")); n != 5 {
		t.Errorf("hotels shown = %d, want all 5", n)
	}
}
