package ground

import (
	"fmt"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// dropUnpricedTwins removes a row without a price when a row with one leaves and
// arrives at the same minutes between the same cities, by the same kind of
// transport and with as many changes. A timetable source names stations its own
// way ("S+U Berlin Hauptbahnhof" for "Berlin Hbf"), so the merge by station
// leaves both.
func dropUnpricedTwins(routes []models.GroundRoute) []models.GroundRoute {
	key := func(r models.GroundRoute) string {
		from, err := time.Parse(time.RFC3339, r.Departure.Time)
		to, err2 := time.Parse(time.RFC3339, r.Arrival.Time)
		if err != nil || err2 != nil {
			return ""
		}
		return strings.ToLower(fmt.Sprintf("%s|%s|%s|%d|%d|%d", r.Type, r.Departure.City, r.Arrival.City,
			from.Unix()/60, to.Unix()/60, r.Transfers))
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
