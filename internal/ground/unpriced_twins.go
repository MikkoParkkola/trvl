package ground

import (
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// dropUnpricedTwins removes a row without a price when a row with one leaves and
// arrives at the same minutes between the same cities, by the same kind of
// transport and with as many changes. A timetable source names stations its own
// way ("S+U Berlin Hauptbahnhof" for "Berlin Hbf"), so the merge by station
// leaves both.
func dropUnpricedTwins(routes []models.GroundRoute) []models.GroundRoute {
	key := func(r models.GroundRoute) string {
		if len(r.Departure.Time) < 16 || len(r.Arrival.Time) < 16 {
			return ""
		}
		return strings.ToLower(fmt.Sprintf("%s|%s|%s|%s|%s|%d", r.Type, r.Departure.City, r.Arrival.City,
			r.Departure.Time[:16], r.Arrival.Time[:16], r.Transfers))
	}
	priced := map[string]bool{}
	for _, r := range routes {
		if r.Price > 0 {
			priced[key(r)] = true
		}
	}
	delete(priced, "")
	kept := routes[:0]
	for _, r := range routes {
		if r.Price > 0 || !priced[key(r)] {
			kept = append(kept, r)
		}
	}
	return kept
}
