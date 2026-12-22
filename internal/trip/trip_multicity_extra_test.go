package trip

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestOptimizeMultiCity_TwoCities_LiveAPI exercises optimizeRoute with 2 cities,
// which causes the `if used[i] { continue }` branch in the visit closure to run
// during permutation traversal.
// Requires TRVL_TEST_LIVE_INTEGRATIONS=1 (uses live flight price API).
func TestOptimizeMultiCity_TwoCities_LiveAPI(t *testing.T) {
	if os.Getenv("TRVL_TEST_LIVE_INTEGRATIONS") == "" {
		t.Skip("skipping live-API test; set TRVL_TEST_LIVE_INTEGRATIONS=1 to run")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result, err := OptimizeMultiCity(ctx, "HEL", []string{"AMS", "CDG"}, MultiCityOptions{
		DepartDate: time.Now().AddDate(0, 2, 0).Format("2006-01-02"), // a future date
	})
	if err != nil {
		t.Fatalf("optimize: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	// A provider may rightly have no fare for a leg: at most 2! = 2 priced
	// orders, both cities on success. Exact counts are tested on fixed fares.
	if result.Permutations > 2 || (result.Success && len(result.OptimalOrder) != 2) {
		t.Errorf("permutations = %d, order = %v", result.Permutations, result.OptimalOrder)
	}
}

// TestOptimizeMultiCity_TwoCities_NoNetworkFallback runs OptimizeMultiCity with
// 2 cities without network: no leg has a fare, so there is no route and no total.
func TestOptimizeMultiCity_TwoCities_NoNetworkFallback(t *testing.T) {
	// A cancelled context makes every leg search fail without a network call
	// (MIK-8107); no leg has a fare then, and the answer names the legs.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := OptimizeMultiCity(ctx, "HEL", []string{"AMS", "CDG"}, MultiCityOptions{
		DepartDate: "2026-08-15",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Success || result.TotalCost != 0 || !strings.Contains(result.Error, "no fare for") {
		t.Errorf("result = %+v, want a failure naming the legs without a fare, with no total", result)
	}
}
