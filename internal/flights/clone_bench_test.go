package flights

import (
	"reflect"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// BenchmarkCloneFlightSearchResult measures the deep copy every singleflight
// caller and cache hit now pays (#831): 100 flights with every reference field
// filled, the worst case for the per-flight Clone.
func BenchmarkCloneFlightSearchResult(b *testing.B) {
	var one models.FlightResult
	testutil.FillRefs(b, reflect.ValueOf(&one).Elem())
	shared := &models.FlightSearchResult{Flights: make([]models.FlightResult, 100)}
	for i := range shared.Flights {
		shared.Flights[i] = one
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = cloneFlightSearchResult(shared)
	}
}
