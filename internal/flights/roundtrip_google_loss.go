package flights

import (
	"fmt"
	"strings"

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

// noteGoogleLeftOut adds to the round-trip composer status (the last one in
// statuses) how many Google round-trip rows the result does not show and
// why: the plausibility checks, or the limit on rows shown. A table without
// Google rows must never read as if Google had answered nothing (MIK-11488).
// Google's own status, which carries its filter disclosure, is left alone.
func noteGoogleLeftOut(statuses []models.ProviderStatus, in, checked, shown int) {
	if !redProofRT1Off || shown >= in || len(statuses) == 0 {
		return
	}
	note := fmt.Sprintf("%d of %d Google round-trip rows left out of the result: %d failed the plausibility checks, %d were beyond the %d rows shown",
		in-shown, in, in-checked, checked-shown, roundTripMaxResults)
	last := &statuses[len(statuses)-1]
	last.FixHintCode = models.FixHintRowsLeftOut
	last.FixHint = strings.TrimPrefix(last.FixHint+"; "+note, "; ")
}
