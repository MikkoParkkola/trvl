package ground

import "testing"

// Ferryhopper gives the clock time at the port, with the port's offset or with
// a wrong "Z". The offset is kept, the "Z" is not, and the duration comes from
// the times as sent (MIK-11598).
func TestFerryhopperTimesAreClockTimesAtThePort(t *testing.T) {
	seg := func(dep, arr string) []ferryhopperItinerary {
		return []ferryhopperItinerary{{Segments: []ferryhopperSegment{{DepartureDateTime: dep, ArrivalDateTime: arr}}}}
	}
	for _, tc := range []struct {
		dep, arr, wantDep, wantArr string
		minutes                    int
	}{
		{"2027-02-10T07:30:00Z", "2027-02-10T09:30:00Z", "2027-02-10T07:30:00", "2027-02-10T09:30:00", 120},
		{"2026-07-15T17:00:00+03:00", "2026-07-16T09:30:00+02:00", "2026-07-15T17:00:00+03:00", "2026-07-16T09:30:00+02:00", 1050},
		{"2027-02-10T07:30:00", "2027-02-10T09:30:00", "2027-02-10T07:30:00", "2027-02-10T09:30:00", 120},
	} {
		r := ferryhopperBuildRoutes(seg(tc.dep, tc.arr))[0]
		if r.Departure.Time != tc.wantDep || r.Arrival.Time != tc.wantArr || r.Duration != tc.minutes {
			t.Errorf("%s to %s = %s to %s, %d min; want %s to %s, %d min",
				tc.dep, tc.arr, r.Departure.Time, r.Arrival.Time, r.Duration, tc.wantDep, tc.wantArr, tc.minutes)
		}
	}
}
