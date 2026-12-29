// Package nlsearch parses free-form natural-language travel queries into
// structured search parameters. It is shared with the MCP search_natural
// tool path so the CLI and the AI surface use identical parsing semantics
// for the basic intent + weekend resolution. The CLI surface additionally
// extracts IATA codes and "from X to Y" patterns so it can dispatch real
// searches without an LLM.
package nlsearch

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Params holds the structured parameters extracted from a free-form query.
type Params struct {
	Intent        string   `json:"intent"`          // "route", "flight", "hotel", "deals"
	Origin        string   `json:"origin"`          // IATA code (uppercase) when extractable
	Destination   string   `json:"destination"`     // IATA code (uppercase) when extractable
	Date          string   `json:"date"`            // ISO 8601 calendar date or empty
	ReturnDate    string   `json:"return_date"`     // ISO 8601 calendar date or empty
	CheckIn       string   `json:"check_in"`        // ISO 8601 calendar date (hotels)
	CheckOut      string   `json:"check_out"`       // ISO 8601 calendar date (hotels)
	MaxBudget     float64  `json:"max_budget"`      // 0 = unlimited
	TravelerCount int      `json:"traveler_count"`  // 0 = unspecified (default 1 or 2)
	Modes         []string `json:"transport_modes"` // "flight", "train", "bus", "ferry"
	Location      string   `json:"location"`        // hotel location when intent=hotel
}

// iataPattern matches a 3-letter uppercase IATA airport code.
var iataPattern = regexp.MustCompile(`\b([A-Z]{3})\b`)

// fromToPattern captures "from X to Y" with X and Y being IATA codes.
var fromToPattern = regexp.MustCompile(`(?i)from\s+([A-Z]{3})\s+to\s+([A-Z]{3})\b`)

// isoDatePattern captures ISO 8601 calendar dates (year-month-day, dash-separated).
var isoDatePattern = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})\b`)

// naturalDatePattern captures "<day> <Month> <year>" e.g. "7 May 2026".
var naturalDatePattern = regexp.MustCompile(`(?i)\b(\d{1,2})\s+(jan|january|feb|february|mar|march|apr|april|may|jun|june|jul|july|aug|august|sep|september|sept|oct|october|nov|november|dec|december)\s+(\d{4})\b`)

// naturalDateAltPattern captures "<Month> <day>,? <year>" e.g. "May 7, 2026".
var naturalDateAltPattern = regexp.MustCompile(`(?i)\b(jan|january|feb|february|mar|march|apr|april|may|jun|june|jul|july|aug|august|sep|september|sept|oct|october|nov|november|dec|december)\s+(\d{1,2}),?\s+(\d{4})\b`)

// monthNumberByName maps short and long month names (lowercase) to month numbers.
var monthNumberByName = map[string]int{
	"jan": 1, "january": 1,
	"feb": 2, "february": 2,
	"mar": 3, "march": 3,
	"apr": 4, "april": 4,
	"may": 5,
	"jun": 6, "june": 6,
	"jul": 7, "july": 7,
	"aug": 8, "august": 8,
	"sep": 9, "sept": 9, "september": 9,
	"oct": 10, "october": 10,
	"nov": 11, "november": 11,
	"dec": 12, "december": 12,
}

// cityToIATAOnce builds the reverse lookup table from models.AirportNames
// exactly once. Names with airport disambiguation suffixes ("London Heathrow",
// "Paris CDG") are also indexed by their bare city name pointing at the
// alphabetically-first IATA so common queries like "from Helsinki to London"
// resolve to a primary airport.
var (
	cityToIATAOnce sync.Once
	cityIATAIndex  map[string]string
)

func ensureCityIATAIndex() {
	cityToIATAOnce.Do(func() {
		cityIATAIndex = make(map[string]string, len(models.AirportNames)*2)
		for code, name := range models.AirportNames {
			lower := strings.ToLower(strings.TrimSpace(name))
			if lower == "" {
				continue
			}
			if _, exists := cityIATAIndex[lower]; !exists {
				cityIATAIndex[lower] = code
			}
			// Also index the bare first word for "Helsinki", "Prague", "Amsterdam".
			if idx := strings.IndexAny(lower, " -"); idx > 0 {
				bare := lower[:idx]
				if _, exists := cityIATAIndex[bare]; !exists {
					cityIATAIndex[bare] = code
				}
			}
		}
		// Common manual aliases / disambiguation winners.
		// When multiple airports share a city name we pick the primary
		// one most users mean by default.
		manual := map[string]string{
			"london":        "LHR",
			"paris":         "CDG",
			"new york":      "JFK",
			"new york city": "JFK",
			"nyc":           "JFK",
			"rome":          "FCO",
			"milan":         "MXP",
			"berlin":        "BER",
			"chicago":       "ORD",
			"los angeles":   "LAX",
			"la":            "LAX",
			"san francisco": "SFO",
			"sf":            "SFO",
			"tokyo":         "HND",
			"moscow":        "SVO",
			"beijing":       "PEK",
			"shanghai":      "PVG",
			"istanbul":      "IST",
			"helsinki":      "HEL",
			"amsterdam":     "AMS",
			"prague":        "PRG",
			"krakow":        "KRK",
			"warsaw":        "WAW",
			"copenhagen":    "CPH",
			"oslo":          "OSL",
			"stockholm":     "ARN",
			"dublin":        "DUB",
			"barcelona":     "BCN",
			"madrid":        "MAD",
			"lisbon":        "LIS",
			"frankfurt":     "FRA",
			"munich":        "MUC",
			"vienna":        "VIE",
			"zurich":        "ZRH",
			"geneva":        "GVA",
			"brussels":      "BRU",
			"budapest":      "BUD",
			"athens":        "ATH",
			"riga":          "RIX",
			"tallinn":       "TLL",
			"vilnius":       "VNO",
			// Nordic / Arctic destinations frequently asked for by name but
			// absent (or ambiguous) in the bundled AirportNames table.
			"tromso":    "TOS",
			"tromsø":    "TOS",
			"reykjavik": "KEF",
			"bergen":    "BGO",
			"bodo":      "BOO",
			"bodø":      "BOO",
			"kiruna":    "KRN",
			"rovaniemi": "RVN",
			"trondheim": "TRD",
		}
		for k, v := range manual {
			cityIATAIndex[k] = v
		}
	})
}

// cityToIATA resolves a city name (case-insensitive) to its primary IATA
// airport code, or returns "" when no match is found.
func cityToIATA(name string) string {
	ensureCityIATAIndex()
	clean := strings.ToLower(strings.TrimSpace(name))
	if clean == "" {
		return ""
	}
	if code, ok := cityIATAIndex[clean]; ok {
		return code
	}
	if codes := models.ResolveCityToAirports(clean); len(codes) > 0 {
		return codes[0]
	}
	return ""
}

// codeOrTown resolves a three-letter word to an airport code: the town of that
// name when it is one, else the word itself.
func codeOrTown(word string) string {
	if !models.IsAirportToken(word) {
		if code := cityToIATA(word); code != "" {
			return code
		}
	}
	return strings.ToUpper(word)
}

// maxPlaceWords is the length of the longest city name, "Ho Chi Minh City".
const maxPlaceWords = 4

// placesAroundTo finds the places before and after a "to" in the query. shared
// is true when a name there fits several cities, so that nothing is guessed.
func placesAroundTo(query string) (origin, destination string, shared bool) {
	words := strings.Fields(query)
	for i, w := range words {
		if !strings.EqualFold(w, "to") {
			continue
		}
		before, after := words[:i], words[i+1:]
		for n := min(maxPlaceWords, len(after)); n > 0 && destination == "" && !shared; n-- {
			destination, shared = placeCode(after[:n])
		}
		if destination == "" && !shared {
			continue
		}
		sharedOrigin := false
		for n := min(maxPlaceWords, len(before)); n > 0 && origin == "" && !sharedOrigin; n-- {
			origin, sharedOrigin = placeCode(before[len(before)-n:])
		}
		return origin, destination, shared || sharedOrigin
	}
	return "", "", false
}

// placeCode resolves words that are exactly one place: a city, or an airport
// code in capitals or of the hand-made table.
func placeCode(words []string) (code string, shared bool) {
	name := strings.Trim(strings.Join(words, " "), ",.;:!?\"'()")
	up := strings.ToUpper(name)
	if _, known := models.LookupAirport(name); known && (name == up || models.AirportNames[up] != "") && !commonEnglishUppercase[up] {
		return up, false
	}
	if code := cityToIATA(name); code != "" {
		return code, false
	}
	return "", len(name) > 3 && len(models.AirportsInCity(name)) > 0
}

// extractNaturalDate looks for "<day> <Month> <year>" or "<Month> <day>, <year>"
// patterns in the query and converts the first match to ISO 8601 calendar form.
// Returns "" when no match is found.
func extractNaturalDate(query string) string {
	if m := naturalDatePattern.FindStringSubmatch(query); len(m) == 4 {
		day := m[1]
		month := monthNumberByName[strings.ToLower(m[2])]
		year := m[3]
		if month > 0 {
			d := 0
			_, _ = fmt.Sscanf(day, "%d", &d)
			if d >= 1 && d <= 31 {
				if date := fmt.Sprintf("%s-%02d-%02d", year, month, d); validISODate(date) {
					return date
				}
			}
		}
	}
	if m := naturalDateAltPattern.FindStringSubmatch(query); len(m) == 4 {
		month := monthNumberByName[strings.ToLower(m[1])]
		day := m[2]
		year := m[3]
		if month > 0 {
			d := 0
			_, _ = fmt.Sscanf(day, "%d", &d)
			if d >= 1 && d <= 31 {
				if date := fmt.Sprintf("%s-%02d-%02d", year, month, d); validISODate(date) {
					return date
				}
			}
		}
	}
	return ""
}

func validISODate(date string) bool {
	parsed, err := time.Parse(time.DateOnly, date)
	return err == nil && parsed.Format(time.DateOnly) == date
}

// Heuristic extracts travel intent and parameters from a free-form query
// using keyword matching and simple date resolution. `today` must be in
// ISO 8601 calendar form.
//
// Extraction order:
//  1. Intent detection (hotel/flight/deals/route default).
//  2. IATA codes via fromToPattern (uppercase), then the places
//     on both sides of a "to", then bare 3-letter uppercase tokens.
//  3. ISO 8601 dates, then natural-language dates ("7 May 2026", "May 7 2026").
//  4. "next weekend" / "this weekend" relative dates (only if no date found).
func Heuristic(query, today string) Params {
	lower := strings.ToLower(query)
	upper := strings.ToUpper(query)

	p := Params{Intent: "route"}

	// 1. Intent detection.
	switch {
	case strings.Contains(lower, "hotel") || strings.Contains(lower, "hostel") ||
		strings.Contains(lower, "accommodation") || strings.Contains(lower, "stay") ||
		strings.Contains(lower, "sleep") || strings.Contains(lower, "room") ||
		strings.Contains(lower, "check-in") || strings.Contains(lower, "check in"):
		p.Intent = "hotel"
	case strings.Contains(lower, "fly ") || strings.Contains(lower, "flying") ||
		strings.Contains(lower, "flight") || strings.Contains(lower, "airport"):
		p.Intent = "flight"
	case strings.Contains(lower, "deal") || strings.Contains(lower, "inspiration"):
		p.Intent = "deals"
	}

	// 2a. Places on both sides of a "to": "from Helsinki to Prague",
	// "New York to London", "HEL to San Jose".
	var shared bool
	p.Origin, p.Destination, shared = placesAroundTo(query)

	// 2b. "from X to Y" with three letters each, for codes that are no airport
	// (LON) and airport codes in lower case.
	if m := fromToPattern.FindStringSubmatch(query); len(m) == 3 && !shared {
		p.Origin = cmp.Or(p.Origin, codeOrTown(m[1]))
		p.Destination = cmp.Or(p.Destination, codeOrTown(m[2]))
	}

	// 2c. Bare uppercase IATA fallback.
	// Not when a place fits several cities: "San Jose" is not San Diego's SAN.
	typed := upper
	if p.Origin != "" || p.Destination != "" {
		typed = query // one place is known: "fly" is no code beside it, "HEL" is
	}
	if !shared && (p.Origin == "" || p.Destination == "") {
		if codes := iataPattern.FindAllString(typed, -1); len(codes) > 0 {
			filtered := filterFalsePositiveIATA(codes)
			filtered = slices.DeleteFunc(filtered, func(c string) bool { return c == p.Origin || c == p.Destination })
			if p.Origin == "" && p.Destination == "" {
				if len(filtered) >= 2 {
					p.Origin = filtered[0]
					p.Destination = filtered[1]
				} else if len(filtered) == 1 {
					p.Destination = filtered[0]
				}
			} else if p.Destination == "" && len(filtered) >= 1 {
				p.Destination = filtered[0]
			} else if p.Origin == "" && len(filtered) >= 1 {
				p.Origin = filtered[0]
			}
		}
	}

	// 3a. ISO 8601 dates.
	if dates := isoDatePattern.FindAllString(query, -1); len(dates) > 0 {
		validDates := make([]string, 0, len(dates))
		for _, date := range dates {
			if validISODate(date) {
				validDates = append(validDates, date)
			}
		}
		if len(validDates) > 0 {
			p.Date = validDates[0]
			p.CheckIn = validDates[0]
			if len(validDates) >= 2 {
				p.ReturnDate = validDates[1]
				p.CheckOut = validDates[1]
			}
		}
	}

	// 3b. Natural-language dates ("7 May 2026", "May 7 2026") — only if no
	// ISO date was found.
	if p.Date == "" {
		if natural := extractNaturalDate(query); natural != "" {
			p.Date = natural
			p.CheckIn = natural
		}
	}

	// 4. Relative weekend dates — only if no date was extracted.
	if p.Date == "" && (strings.Contains(lower, "next weekend") || strings.Contains(lower, "this weekend")) {
		t, _ := models.ParseDate(today)
		daysUntilSat := (6 - int(t.Weekday()) + 7) % 7
		if daysUntilSat == 0 {
			daysUntilSat = 7
		}
		sat := t.AddDate(0, 0, daysUntilSat)
		mon := sat.AddDate(0, 0, 2)
		p.Date = sat.Format("2006-01-02")
		p.CheckIn = p.Date
		p.CheckOut = mon.Format("2006-01-02")
	}

	// 5. Hotel location: when intent=hotel and we have a destination IATA,
	// surface it as Location too so the dispatcher has one source of truth.
	if p.Intent == "hotel" && p.Location == "" && p.Destination != "" {
		p.Location = p.Destination
	}

	return p
}

// commonEnglishUppercase lists three-letter words that look like IATA codes
// but are common English words. This is intentionally narrow — we only need
// to filter the words that actually appear in travel queries.
var commonEnglishUppercase = map[string]bool{
	"THE": true, "AND": true, "FOR": true, "ARE": true, "BUT": true,
	"NOT": true, "YOU": true, "ALL": true, "CAN": true, "HER": true,
	"WAS": true, "ONE": true, "OUR": true, "OUT": true, "DAY": true,
	"GET": true, "HAS": true, "HIM": true, "HIS": true, "HOW": true,
	"MAN": true, "NEW": true, "NOW": true, "OLD": true, "SEE": true,
	"TWO": true, "WAY": true, "WHO": true, "BOY": true, "DID": true,
	"ITS": true, "LET": true, "PUT": true, "SAY": true, "SHE": true,
	"TOO": true, "USE": true, "DAD": true, "MOM": true, "MAY": true,
	"USA": true, // ambiguous: could be a country code, not an airport
	// Currency codes and travel-jargon fragments that uppercase into apparent
	// IATA codes ("under EUR 120" → EUR, "red-eye" → RED, "via X" → VIA).
	"EUR": true, "USD": true, "GBP": true, "RED": true, "VIA": true,
}

func filterFalsePositiveIATA(codes []string) []string {
	out := make([]string, 0, len(codes))
	for _, c := range codes {
		if !commonEnglishUppercase[c] {
			out = append(out, c)
		}
	}
	return out
}
