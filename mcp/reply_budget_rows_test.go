package mcp

import (
	"encoding/json"
	"testing"
)

// liveHotelRowBytes is the average marshalled hotel row measured live for
// Vienna on 2026-12-03 (#825), when 11 such rows fit the 50 KB budget.
const liveHotelRowBytes = 1812

// liveSizeHotelFixture stubs n hotels whose rows marshal to about
// liveHotelRowBytes each.
func liveSizeHotelFixture(t *testing.T, n int) {
	t.Helper()
	base, err := json.Marshal(budgetHotel(0, 40, 7.0, 0))
	if err != nil {
		t.Fatal(err)
	}
	stubHotelSearch(t, budgetHotelFixture(n, liveHotelRowBytes-len(base)))
}

func callHotelsVia(t *testing.T, via string) groundCall {
	t.Helper()
	if via == "travel" {
		return callGroundTool(t, "travel", map[string]any{"intent": "search_hotels", "params": budgetHotelArgs})
	}
	return callGroundTool(t, "search_hotels", budgetHotelArgs)
}

// A Vienna-sized hotel search shows at least twice the 11 rows that fit
// while every reply also carried a full JSON text copy (#825).
func TestReplyBudgetLiveSizeHotelsDoubleTheRows(t *testing.T) {
	liveSizeHotelFixture(t, 104)
	for _, via := range []string{"search_hotels", "travel"} {
		t.Run(via, func(t *testing.T) {
			got := callHotelsVia(t, via)
			if got.isError {
				t.Fatalf("isError: %s", got.errText)
			}
			assertUnderPromise(t, got)
			assertPointerReply(t, got)
			shown := len(rowNames(replyBody(t, got), "hotels", "name"))
			t.Logf("hotels shown = %d of 104", shown)
			if shown < 22 {
				t.Errorf("hotels shown = %d of 104, want at least 22 (twice the 11 of #825)", shown)
			}
		})
	}
}

// Rows that fit only once the JSON copy is gone all stay: the pointer step
// comes before any row is cut.
func TestReplyBudgetPointerAloneKeepsEveryRow(t *testing.T) {
	liveSizeHotelFixture(t, 18) // ~33 KB once, ~66 KB with the JSON copy
	for _, via := range []string{"search_hotels", "travel"} {
		t.Run(via, func(t *testing.T) {
			got := callHotelsVia(t, via)
			if got.isError {
				t.Fatalf("isError: %s", got.errText)
			}
			assertUnderPromise(t, got)
			assertPointerReply(t, got)
			body := replyBody(t, got)
			if n := len(rowNames(body, "hotels", "name")); n != 18 {
				t.Errorf("hotels shown = %d, want all 18", n)
			}
			if o := bodyInt(body, "budget_omitted"); o != 0 {
				t.Errorf("budget_omitted = %d, want 0", o)
			}
		})
	}
}

// A reply that fits with the JSON copy keeps it, as the MCP spec asks.
func TestReplyBudgetSmallReplyKeepsJSONCopy(t *testing.T) {
	liveSizeHotelFixture(t, 5)
	got := callHotelsVia(t, "search_hotels")
	if got.isError {
		t.Fatalf("isError: %s", got.errText)
	}
	assertTextCopyMatches(t, got)
	if n := len(rowNames(replyBody(t, got), "hotels", "name")); n != 5 {
		t.Errorf("hotels shown = %d, want all 5", n)
	}
}
