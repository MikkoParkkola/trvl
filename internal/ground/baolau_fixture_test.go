package ground

import "encoding/json"

// Baolau test data. Every value is invented; only the field names follow the
// shape of the provider's answer (departures, legs, fares, price_from,
// prices_checked_at, page_url, note). The reference clock for these tests is
// baolauTestNow, so a "fresh" check is one made the day before.

const (
	baolauTestDate    = "2027-02-10"
	baolauTestPageURL = "https://www.baolau.com/en/s/hue/hoi-an/all/2027-02-10?source=mcp"
)

type bm = map[string]any

func baolauFare(code, name, status string, price float64) bm {
	f := bm{"code": code, "name": name, "status": status}
	if price > 0 {
		f["price"] = price
	}
	return f
}

func baolauLeg(mode, operator, from, to, dep, arr string, minutes int, fares ...bm) bm {
	return bm{"mode": mode, "operator": operator, "from": from, "to": to, "departs": dep, "arrives": arr, "duration_minutes": minutes, "fares": fares}
}

func baolauDeparture(id, dep, arr string, minutes int, priceFrom float64, checked, status string, legs ...bm) bm {
	d := bm{"result_id": id, "departs": dep, "arrives": arr, "duration_minutes": minutes, "legs": legs}
	if priceFrom > 0 {
		d["price_from"] = priceFrom
	}
	if checked != "" {
		d["prices_checked_at"] = checked
	}
	if status != "" {
		d["status"] = status
	}
	return d
}

// baolauInventedAnswer is a search_routes answer with one of each case the
// mapper must tell apart: a fresh bus fare, a fresh train fare, a two-leg
// trip, a stale price, a sold-out train and a departure with a plane leg.
func baolauInventedAnswer() bm {
	d := baolauTestDate
	return bm{
		"departures": []bm{
			baolauDeparture("inv-1", d+" 05:30", d+" 08:10", 160, 7.5, "2026-12-22T10:00:00+07:00", "",
				baolauLeg("bus", "Riverside Coaches", "Riverside Hue Depot", "Riverside Hoi An Depot", d+" 05:30", d+" 08:10", 160,
					baolauFare("RS1", "Seat", "available", 7.5))),
			baolauDeparture("inv-2", d+" 09:00", d+" 11:30", 150, 5, "2026-12-23T07:00:00+07:00", "",
				baolauLeg("train", "Sample Rail", "Hue Station", "Hoi An Station", d+" 09:00", d+" 11:30", 150,
					baolauFare("HARD", "Hard seat", "available", 5),
					baolauFare("SOFT", "Soft seat", "available", 8))),
			baolauDeparture("inv-3", d+" 12:00", d+" 16:00", 240, 9, "2026-12-20T10:00:00+07:00", "",
				baolauLeg("train", "Sample Rail", "Hue Station", "Middle Junction", d+" 12:00", d+" 13:30", 90,
					baolauFare("HARD", "Hard seat", "available", 4)),
				baolauLeg("bus", "Riverside Coaches", "Middle Junction Stop", "Hoi An Depot", d+" 14:00", d+" 16:00", 120,
					baolauFare("RS1", "Seat", "available", 5))),
			baolauDeparture("inv-4", d+" 14:00", d+" 16:30", 150, 6, "2026-12-01T10:00:00+07:00", "",
				baolauLeg("bus", "Riverside Coaches", "Riverside Hue Depot", "Riverside Hoi An Depot", d+" 14:00", d+" 16:30", 150,
					baolauFare("RS1", "Seat", "available", 6))),
			baolauDeparture("inv-5", d+" 18:00", d+" 20:30", 150, 0, "", "sold_out",
				baolauLeg("train", "Sample Rail", "Hue Station", "Hoi An Station", d+" 18:00", d+" 20:30", 150,
					baolauFare("HARD", "Hard seat", "sold_out", 0))),
			baolauDeparture("inv-6", d+" 10:00", d+" 10:50", 50, 40, "2026-12-22T10:00:00+07:00", "",
				baolauLeg("plane", "Sample Air", "HUI", "DAD", d+" 10:00", d+" 10:50", 50,
					baolauFare("Y", "Economy", "available", 40))),
		},
		"page_url": baolauTestPageURL,
		"note":     "Showing 25 of 51 departures; filter by mode for all of one kind.",
		"currency": "USD",
	}
}

func baolauInventedJSON() []byte {
	b, _ := json.Marshal(baolauInventedAnswer())
	return b
}
