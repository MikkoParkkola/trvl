package flights

import "github.com/MikkoParkkola/trvl/internal/models"

// nonstopWays counts the directions f flies nonstop: 2 for a round trip that is
// nonstop both ways. A direction counts only when the legs show it: a source
// that sums a direction with stops up in one leg says nothing about which one
// has them.
func nonstopWays(f models.FlightResult) int {
	var out, in int
	for _, l := range f.Legs {
		if l.Direction == "inbound" {
			in++
		} else {
			out++
		}
	}
	if max(out-1, 0)+max(in-1, 0) != f.Stops {
		return 0
	}
	ways := 0
	for _, legs := range []int{out, in} {
		if legs == 1 {
			ways++
		}
	}
	return ways
}

// capRoundTripRows cuts a sorted list to limit rows and keeps the sort order.
// Two rows survive the cut even when limit cheaper ones come first: the first
// single-ticket round trip inside the departure window, when one is asked
// (#472), and the first row that is nonstop in the most directions, so a list
// of long cheap trips never hides that a nonstop exists (MIK-11661). They take
// the places of the last rows.
func capRoundTripRows(rows []models.FlightResult, earliest, latest string, limit int) []models.FlightResult {
	if limit <= 0 || len(rows) <= limit {
		return rows
	}
	windowed := earliest != "" || latest != ""
	reserved := map[int]bool{}
	nonstop, most := -1, 0
	for i, f := range rows {
		if windowed {
			if !directionalDeparturesInWindow(f, earliest, latest) {
				continue
			}
			if f.FareType == models.FareRoundTrip && len(reserved) == 0 {
				reserved[i] = true
			}
		}
		if ways := nonstopWays(f); ways > most {
			nonstop, most = i, ways
		}
	}
	if nonstop >= 0 && len(reserved) < limit {
		reserved[nonstop] = true
	}
	free := limit - len(reserved)
	kept := make([]models.FlightResult, 0, limit)
	for i, f := range rows {
		if reserved[i] {
			kept = append(kept, f)
		} else if free > 0 {
			kept = append(kept, f)
			free--
		}
	}
	return kept
}
