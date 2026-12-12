package deals

import "testing"

// MIK-11342: a Google deal carries the source key, so the flights output can
// name where it came from instead of printing a blank label.
func TestGoogleDealSourceHasADisplayName(t *testing.T) {
	if name := SourceNames[googleDealSource]; name != "Google Flights" {
		t.Fatalf("SourceNames[%q] = %q, want Google Flights", googleDealSource, name)
	}
	found := false
	for _, k := range AllSources {
		if k == googleDealSource {
			found = true
		}
	}
	if !found {
		t.Fatalf("%q is not one of AllSources", googleDealSource)
	}
}
