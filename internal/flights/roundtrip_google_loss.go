package flights

import (
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// googleProvider is the Provider of a Google Flights row.
const googleProvider = "google_flights"

// countProvider counts the rows from one provider.
func countProvider(flights []models.FlightResult, provider string) int {
	n := 0
	for _, f := range flights {
		if f.Provider == provider {
			n++
		}
	}
	return n
}

// noteGoogleLeftOut says, on Google's native round-trip status, how many of
// its rows the result does not show and why: the plausibility checks, or the
// cap on the cheapest rows shown. A table without Google rows must never
// read as if Google had answered nothing (MIK-11488 RT.2).
func noteGoogleLeftOut(statuses []models.ProviderStatus, in, checked, shown int) {
	if shown >= in {
		return
	}
	for i := range statuses {
		if statuses[i].ID != "native_roundtrip:google_flights" {
			continue
		}
		statuses[i].FixHintCode = models.FixHintRowsLeftOut
		statuses[i].FixHint = fmt.Sprintf("%d of %d Google round-trip rows left out of the result: %d failed the plausibility checks, %d were beyond the %d cheapest rows shown",
			in-shown, in, in-checked, checked-shown, roundTripMaxResults)
		return
	}
}
