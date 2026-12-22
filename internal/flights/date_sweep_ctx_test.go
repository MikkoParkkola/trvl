package flights

import (
	"context"
	"testing"
)

// A search that is already part of a sweep joins it: the stop list the sweep
// built is the one its later searches read, not a fresh one.
func TestWithDateSweepReusesTheSweepsStopList(t *testing.T) {
	outer := WithDateSweep(context.Background())
	first := stopsOf(outer)
	if first == nil || !InDateSweep(outer) {
		t.Fatal("WithDateSweep set no marker or no stop list")
	}
	if inner := stopsOf(withDateSweep(outer)); inner != first {
		t.Fatal("a sweep started inside a sweep replaced the stop list")
	}
	if stopsOf(WithDateSweep(context.Background())) == first {
		t.Fatal("two separate sweeps share one stop list")
	}
}
