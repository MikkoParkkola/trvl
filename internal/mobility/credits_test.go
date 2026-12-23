package mobility

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/credits"
)

func TestBikesCreditIsTheSharedLine(t *testing.T) {
	t.Parallel()
	if CityBikesAttribution != credits.Line(credits.CityBikes) {
		t.Fatalf("CityBikesAttribution = %q, want %q", CityBikesAttribution, credits.Line(credits.CityBikes))
	}
}
