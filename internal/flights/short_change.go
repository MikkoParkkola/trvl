package flights

import (
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// shortChangeMinutes is the shortest change between separate tickets that gets
// no extra warning. Joined trips were measured to pay from this length on;
// shorter changes were not measured.
const shortChangeMinutes = 180

// shortChangeWarning is empty when every known change is long enough. A change
// of unknown length is not reported.
func shortChangeWarning(legs []models.FlightLeg) string {
	var short []string
	for i, leg := range legs {
		if m := leg.LayoverMinutes; i > 0 && m > 0 && m < shortChangeMinutes {
			where := "at " + legs[i-1].ArrivalAirport.Code
			if leg.DepartureAirport.Code != legs[i-1].ArrivalAirport.Code {
				where = fmt.Sprintf("from %s to %s, another airport", legs[i-1].ArrivalAirport.Code, leg.DepartureAirport.Code)
			}
			short = append(short, fmt.Sprintf("%dh%02d %s", m/60, m%60, where))
		}
	}
	if len(short) == 0 {
		return ""
	}
	return fmt.Sprintf("Short change: %s. With separate tickets, leave at least %d hours.", strings.Join(short, ", "), shortChangeMinutes/60)
}
