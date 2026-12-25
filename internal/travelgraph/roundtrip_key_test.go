package travelgraph

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/watch"
)

// MIK-10963: round-trip history has its own key kind and must not be pooled
// into the one-way route the nudges are built from.
func TestParseFlightRouteKey_SkipsRoundTrips(t *testing.T) {
	if got, ok := parseFlightRouteKey(watch.FlightRouteKey("AMS", "VLC", "2027-01-15", "", 1)); !ok || got != "AMS-VLC" {
		t.Fatalf("one-way key = %q, %v; want AMS-VLC, true", got, ok)
	}
	if got, ok := parseFlightRouteKey(watch.FlightRouteKey("AMS", "VLC", "2027-01-15", "2027-01-20", 1)); ok {
		t.Fatalf("round-trip key was bucketed into %q", got)
	}
	// A party's fare is a total and must not be pooled with one-adult fares.
	if got, ok := parseFlightRouteKey(watch.FlightRouteKey("AMS", "VLC", "2027-01-15", "", 2)); ok {
		t.Fatalf("two-adult key was bucketed into %q", got)
	}
}
