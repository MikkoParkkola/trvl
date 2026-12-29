// Package baggage provides a static database of airline baggage allowances.
package baggage

import (
	"fmt"
	"sort"
	"strings"
)

// AirlineBaggage holds carry-on and checked baggage rules for an airline.
type AirlineBaggage struct {
	Code              string  `json:"code"`                        // IATA airline code, e.g. "KL"
	Name              string  `json:"name"`                        // Full name, e.g. "KLM"
	CarryOnMaxKg      float64 `json:"carry_on_max_kg"`             // Max cabin bag weight in kg (0 = none stated)
	CarryOnDimensions string  `json:"carry_on_dimensions"`         // Cabin bag, e.g. "55x35x25 cm"
	SmallBag          string  `json:"small_bag,omitempty"`         // Size of the free bag under the seat; empty = not known
	PersonalItem      bool    `json:"personal_item"`               // True if the airline states a free small bag under the seat
	CheckedIncluded   int     `json:"checked_included"`            // Number of checked bags included (0 = none)
	CheckedKg         float64 `json:"checked_kg,omitempty"`        // Weight of the included checked bag
	CheckedFee        float64 `json:"checked_fee_eur"`             // EUR for first checked bag (0 = included or unknown)
	OverheadOnly      bool    `json:"overhead_only"`               // True if only small under-seat bag is free in base fare
	CabinUnconfirmed  bool    `json:"cabin_unconfirmed,omitempty"` // True if the cabin bag of the cheapest fare could not be read
	CheckedOn         string  `json:"checked_on,omitempty"`        // Day the rules were read on the airline's own page
	Notes             string  `json:"notes"`
}

// database holds the rules of each airline's cheapest economy fare, keyed by IATA
// code. An entry with CheckedOn was read on the airline's own page that day.
var database = map[string]AirlineBaggage{
	// --- Full-service European carriers ---
	"KL": {
		Code:              "KL",
		Name:              "KLM",
		CarryOnMaxKg:      12,
		CarryOnDimensions: "55x35x25 cm",
		SmallBag:          "40x30x15 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Basic, sold on some routes, has no cabin bag. Light and up include one; the 12 kg count both bags together. Basic and Light have no checked bag.",
	},
	"AY": {
		Code:              "AY",
		Name:              "Finnair",
		CarryOnMaxKg:      8,
		CarryOnDimensions: "55x40x23 cm",
		SmallBag:          "40x30x15 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Superlight, the cheapest fare in Europe, has only the small bag. No checked bag on Superlight or Light.",
	},
	"AF": {
		Code:              "AF",
		Name:              "Air France",
		CarryOnMaxKg:      12,
		CarryOnDimensions: "55x35x25 cm",
		SmallBag:          "40x30x15 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Basic, sold on medium-haul flights, has no cabin bag; the 12 kg count both bags together. Basic and Light have no checked bag.",
	},
	"LH": {
		Code:              "LH",
		Name:              "Lufthansa",
		CarryOnMaxKg:      8,
		CarryOnDimensions: "55x40x23 cm",
		SmallBag:          "40x30x15 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Basic has no cabin bag and no checked bag.",
	},
	"BA": {
		Code:              "BA",
		Name:              "British Airways",
		CarryOnMaxKg:      0,
		CarryOnDimensions: "56x45x25 cm",
		SmallBag:          "40x30x15 cm",
		PersonalItem:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Basic has a cabin bag but no checked bag.",
	},
	"IB": {
		Code:              "IB",
		Name:              "Iberia",
		CarryOnMaxKg:      10,
		CarryOnDimensions: "56x40x25 cm",
		SmallBag:          "30x40x15 cm",
		PersonalItem:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "All fares have a cabin bag; Basic has no checked bag.",
	},
	"LX": {
		Code:              "LX",
		Name:              "Swiss",
		CarryOnMaxKg:      8,
		CarryOnDimensions: "55x40x23 cm",
		SmallBag:          "40x30x15 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Basic has no cabin bag and no checked bag.",
	},
	"OS": {
		Code:              "OS",
		Name:              "Austrian Airlines",
		CarryOnMaxKg:      8,
		CarryOnDimensions: "55x40x23 cm",
		SmallBag:          "40x30x15 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Basic has no cabin bag and no checked bag.",
	},
	"LO": {
		Code:              "LO",
		Name:              "LOT Polish Airlines",
		CarryOnMaxKg:      8,
		CarryOnDimensions: "55x40x23 cm",
		PersonalItem:      false,
		CheckedIncluded:   1,
		CheckedKg:         23,
		Notes:             "The cheapest fare may have no checked bag.",
	},
	"SK": {
		Code:              "SK",
		Name:              "SAS",
		CarryOnMaxKg:      8,
		CarryOnDimensions: "55x40x23 cm",
		SmallBag:          "40x30x15 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "Light has only the small bag (18 litres) within Europe; outside Europe it has a cabin bag too. No checked bag.",
	},
	"AZ": {
		Code:              "AZ",
		Name:              "ITA Airways",
		CarryOnMaxKg:      8,
		CarryOnDimensions: "55x35x25 cm",
		SmallBag:          "30x40x15 cm",
		PersonalItem:      false,
		CheckedFee:        70,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Light has no checked bag. The cabin bag was not confirmed for that fare.",
		CabinUnconfirmed:  true,
	},
	"TP": {
		Code:              "TP",
		Name:              "TAP Portugal",
		CarryOnMaxKg:      10,
		CarryOnDimensions: "55x40x25 cm",
		SmallBag:          "40x30x15 cm",
		PersonalItem:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "The Discount fare has a cabin bag but no checked bag.",
	},
	"TK": {
		Code:              "TK",
		Name:              "Turkish Airlines",
		CarryOnMaxKg:      8,
		CarryOnDimensions: "55x40x23 cm",
		PersonalItem:      false,
		CheckedIncluded:   1,
		CheckedKg:         23,
		Notes:             "The cheapest fare may have no checked bag.",
	},
	// --- Gulf and Asian carriers ---
	"QR": {
		Code:              "QR",
		Name:              "Qatar Airways",
		CarryOnMaxKg:      7,
		CarryOnDimensions: "50x37x25 cm",
		SmallBag:          "a small purse or briefcase",
		PersonalItem:      true,
		CheckedIncluded:   1,
		CheckedKg:         20,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Lite: 20 kg checked, or one piece of 23 kg to and from Africa and the Americas.",
	},
	"EK": {
		Code:              "EK",
		Name:              "Emirates",
		CarryOnMaxKg:      7,
		CarryOnDimensions: "55x38x22 cm",
		PersonalItem:      false,
		CheckedIncluded:   1,
		CheckedKg:         20,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Special: 20 kg checked, or one piece of 23 kg to and from the Americas and Africa.",
	},
	"SQ": {
		Code:              "SQ",
		Name:              "Singapore Airlines",
		CarryOnMaxKg:      7,
		CarryOnDimensions: "115 cm for the three sides together",
		SmallBag:          "40x30x10 cm",
		PersonalItem:      true,
		CheckedIncluded:   1,
		CheckedKg:         25,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy Lite: 25 kg checked, or two pieces of 23 kg to and from the USA.",
	},
	// --- Low-cost carriers ---
	"FR": {
		Code:              "FR",
		Name:              "Ryanair",
		CarryOnMaxKg:      10,
		CarryOnDimensions: "55x40x20 cm",
		SmallBag:          "40x20x30 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "A 10 kg cabin bag comes with Priority.",
	},
	"W6": {
		Code:              "W6",
		Name:              "Wizz Air",
		CarryOnMaxKg:      10,
		CarryOnDimensions: "55x40x23 cm",
		SmallBag:          "40x30x20 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "A 10 kg cabin bag comes with WIZZ Priority.",
	},
	"U2": {
		Code:              "U2",
		Name:              "easyJet",
		CarryOnDimensions: "56x45x25 cm",
		SmallBag:          "45x36x20 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "The free small bag may weigh 15 kg. The large cabin bag is a paid extra.",
	},
	"DY": {
		Code:              "DY",
		Name:              "Norwegian",
		CarryOnMaxKg:      10,
		CarryOnDimensions: "55x40x23 cm",
		PersonalItem:      false,
		OverheadOnly:      true,
		Notes:             "LowFare has a small bag only; LowFare+ and Flex have a cabin bag.",
	},
	"BT": {
		Code:              "BT",
		Name:              "airBaltic",
		CarryOnMaxKg:      8,
		CarryOnDimensions: "55x40x20 cm",
		SmallBag:          "40x30x15 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedFee:        25,
		CheckedOn:         "2026-12-29",
		Notes:             "Economy MINI, the cheapest fare, has only the small bag.",
	},
	"VY": {
		Code:              "VY",
		Name:              "Vueling",
		CarryOnMaxKg:      10,
		CarryOnDimensions: "55x40x20 cm",
		SmallBag:          "40x30x20 cm",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "Fly Light has only the small bag.",
	},
	"F9": {
		Code:              "F9",
		Name:              "Frontier Airlines",
		CarryOnMaxKg:      16,
		CarryOnDimensions: "24x16x10 in (61x41x25 cm)",
		SmallBag:          "14x18x8 in (36x46x20 cm)",
		PersonalItem:      true,
		OverheadOnly:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "Carry-on (35 lb) and checked bags are paid extras.",
	},
	"B6": {
		Code:              "B6",
		Name:              "JetBlue",
		CarryOnMaxKg:      0,
		CarryOnDimensions: "22x14x9 in (56x36x23 cm)",
		SmallBag:          "17x13x8 in (43x33x20 cm)",
		PersonalItem:      true,
		CheckedOn:         "2026-12-29",
		Notes:             "All fares have a carry-on. First checked bag from USD 50.",
	},
}

// Get returns baggage rules for an airline by its IATA code.
// Returns the rules and true if found, or a zero-value struct and false if not.
func Get(airlineCode string) (AirlineBaggage, bool) {
	ab, ok := database[airlineCode]
	return ab, ok
}

// Find returns the rules for an airline by its code or its name, in any letter
// case. The start of a name is enough when it fits one airline.
func Find(airline string) (AirlineBaggage, bool) {
	airline = strings.TrimSpace(airline)
	if ab, ok := Get(strings.ToUpper(airline)); ok {
		return ab, true
	}
	var found []AirlineBaggage
	for _, ab := range database {
		if strings.EqualFold(ab.Name, airline) {
			return ab, true
		}
		if len(airline) >= 3 && strings.HasPrefix(strings.ToLower(ab.Name), strings.ToLower(airline)) {
			found = append(found, ab)
		}
	}
	if len(found) != 1 {
		return AirlineBaggage{}, false
	}
	return found[0], true
}

// All returns all known airline baggage rules, sorted by airline code.
func All() []AirlineBaggage {
	result := make([]AirlineBaggage, 0, len(database))
	for _, ab := range database {
		result = append(result, ab)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Code < result[j].Code
	})
	return result
}

// BaggageNote returns a short human-readable note about carry-on rules for use
// in hack descriptions. Highlights restrictions relevant to hidden-city / throwaway.
func BaggageNote(airlineCode string) string {
	ab, ok := database[airlineCode]
	if !ok {
		return ""
	}
	if ab.OverheadOnly {
		return fmt.Sprintf("⚠️  %s base fare: only small under-seat bag free — overhead cabin bag costs extra", ab.Name)
	}
	if ab.cabinOpen() {
		return fmt.Sprintf("%s: check on its site whether the cheapest fare has a cabin bag", ab.Name)
	}
	if ab.CarryOnMaxKg == 0 {
		return fmt.Sprintf("✓ %s allows a cabin bag", ab.Name)
	}
	return fmt.Sprintf("✓ %s allows %s carry-on — fits hidden city restriction", ab.Name, formatKg(ab.CarryOnMaxKg))
}

func formatKg(kg float64) string {
	if kg == float64(int(kg)) {
		return fmt.Sprintf("%.0fkg", kg)
	}
	return fmt.Sprintf("%.1fkg", kg)
}

// Lines describes the rules in plain sentences, for the terminal and for
// assistants alike.
func (ab AirlineBaggage) Lines() []string {
	small := "one small bag under the seat"
	if ab.SmallBag != "" {
		small += ", " + ab.SmallBag
	}
	if !ab.PersonalItem {
		small += " (not confirmed)"
	}
	cabin := ab.CarryOnDimensions
	if ab.CarryOnMaxKg > 0 {
		cabin = formatKg(ab.CarryOnMaxKg) + ", " + cabin
	}
	free, extra := "Free:       "+small, ""
	if ab.OverheadOnly {
		extra = "Cabin bag:  costs extra (" + cabin + ")"
	} else {
		extra = "Cabin bag:  free (" + cabin + ")"
	}
	if ab.cabinOpen() {
		extra += ", not confirmed"
	}
	checked := "Checked:    costs extra"
	switch {
	case ab.CheckedIncluded > 0:
		checked = "Checked:    free (" + ab.checkedAllowance() + ")"
	case ab.CheckedFee > 0:
		checked += fmt.Sprintf(", from about EUR %.0f", ab.CheckedFee)
	}
	lines := []string{free, extra, checked, ab.Notes}
	if ab.CheckedOn == "" {
		return append(lines, "trvl could not read these rules on the airline's own site. Check there before you book.")
	}
	return append(lines, "Cheapest economy fare, read on the airline's own site on "+ab.CheckedOn+". Dearer fares include more.")
}

// Row is the short form of the rules for a list of airlines: whether the cabin
// bag is free, and what a checked bag takes.
func (ab AirlineBaggage) Row() (cabin, checked string) {
	cabin, checked = "free", "costs extra"
	if ab.OverheadOnly {
		cabin = "costs extra"
	}
	if ab.cabinOpen() {
		cabin += " (not confirmed)"
	}
	switch {
	case ab.CheckedIncluded > 0:
		checked = ab.checkedAllowance() + " free"
	case ab.CheckedFee > 0:
		checked = fmt.Sprintf("from ~EUR %.0f", ab.CheckedFee)
	}
	if ab.CheckedOn == "" {
		checked += " (not confirmed)"
	}
	return cabin, checked
}

// checkedAllowance is the free checked weight, by the piece when there are
// several.
func (ab AirlineBaggage) checkedAllowance() string {
	if ab.CheckedIncluded > 1 {
		return fmt.Sprintf("%d x %s", ab.CheckedIncluded, formatKg(ab.CheckedKg))
	}
	return formatKg(ab.CheckedKg)
}

// cabinOpen reports whether the cabin bag of the cheapest fare is not confirmed.
func (ab AirlineBaggage) cabinOpen() bool { return ab.CabinUnconfirmed || ab.CheckedOn == "" }
