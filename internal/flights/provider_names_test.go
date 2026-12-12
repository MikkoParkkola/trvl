package flights

import (
	"slices"
	"testing"
)

// MIK-11198: ProviderNames is the list capabilities reports. It is sorted and
// free of repeats, names the two default-search sources, and every other name
// is one that --provider accepts.
func TestProviderNamesAreTheSourcesTrvlShips(t *testing.T) {
	names := ProviderNames()
	if !slices.IsSorted(names) {
		t.Errorf("not sorted: %v", names)
	}
	if len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Errorf("repeats in %v", names)
	}
	for _, want := range []string{"google_flights", "kiwi", "skiplagged", "afklm", "ryanair"} {
		if !slices.Contains(names, want) {
			t.Errorf("%s missing from %v", want, names)
		}
	}
	for _, name := range names {
		if name == "google_flights" || name == "kiwi" {
			continue // run together as the default search, not accepted in a list
		}
		got, err := ParseProviderList(name)
		if err != nil || len(got) != 1 || got[0] != name {
			t.Errorf("--provider %s = %v, %v; want the same name back", name, got, err)
		}
	}
}
