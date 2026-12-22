package flights

import (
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
