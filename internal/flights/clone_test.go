package flights

import (
	"reflect"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// Every pointer, slice, array and map in a flight result, nested ones included,
// is the caller's own after cloning, and every value is equal. The fill is by
// reflection, so a field added to the models later fails here until the clone
// copies it (#831).
func TestCloneFlightSearchResult_SharesNoReferences(t *testing.T) {
	shared := &models.FlightSearchResult{}
	testutil.FillRefs(t, reflect.ValueOf(shared).Elem())
	c := cloneFlightSearchResult(shared)
	if got := testutil.SharedRefs(t, reflect.ValueOf(c).Elem(), reflect.ValueOf(shared).Elem()); len(got) > 0 {
		t.Errorf("clone shares these with the original: %v", got)
	}
	if !reflect.DeepEqual(c, shared) {
		t.Errorf("clone differs from the original:\n got %+v\nwant %+v", c, shared)
	}
}

// Nil slices and pointers stay nil, so a caller can still tell "no saving"
// from an empty one.
func TestCloneFlightSearchResult_KeepsNil(t *testing.T) {
	for name, shared := range map[string]*models.FlightSearchResult{
		"empty result":             {},
		"flight with nil contents": {Flights: []models.FlightResult{{Provider: "kiwi"}}},
		"saving with nil lists":    {HackSaving: &models.HackSaving{Type: "t"}, Destination: &models.DestinationInfo{Location: "x"}},
	} {
		if c := cloneFlightSearchResult(shared); !reflect.DeepEqual(c, shared) {
			t.Errorf("%s: clone = %+v, want %+v", name, c, shared)
		}
	}
	if cloneFlightSearchResult(nil) != nil {
		t.Error("cloneFlightSearchResult(nil) is not nil")
	}
}
