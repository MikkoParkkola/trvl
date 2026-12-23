package preferences

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// MatchesBucket reports whether a city or airport is on the user's bucket list.
// "Iceland" matches Reykjavik and Keflavik. "Balkans" and "Balkan" match the
// cities a ground route to that region actually arrives in.
func MatchesBucket(city, airport string, bucket []string) bool {
	cityKey := Fold(city)
	airportUp := strings.ToUpper(strings.TrimSpace(airport))
	for _, raw := range bucket {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		low := Fold(raw)
		if (cityKey != "" && cityKey == low) || (airportUp != "" && strings.EqualFold(raw, airportUp)) {
			return true
		}
		if cityKey != "" && strings.Contains(low, cityKey) {
			return true
		}
		key := low
		if key == "balkan" {
			key = "balkans"
		}
		for _, alias := range bucketRegionCities[key] {
			if cityKey == alias || strings.EqualFold(airportUp, alias) {
				return true
			}
			if len(alias) >= 5 && strings.Contains(cityKey, alias) {
				return true
			}
		}
	}
	return false
}

// Fold is trvl's one name-matching key: lowercase, trimmed, accents off, so
// "Reykjavík" meets "Reykjavik", "Łódź" meets "Lodz" and "Αθήνα" meets
// "Αθηνα". A mark is dropped only on a Latin or Greek letter, where it is an
// accent; on Cyrillic, kana and other scripts it makes another letter (й is
// not и), so it stays. Letters that carry no separable mark are spelled out.
// The result is a comparison key, not display text.
func Fold(s string) string {
	// Decompose first, so a precomposed "ǿ" becomes "ø" plus a mark and the
	// replacer below still sees the "ø".
	s = letterFold.Replace(norm.NFD.String(strings.ToLower(strings.TrimSpace(s))))
	var b strings.Builder
	dropMarks := false
	for _, r := range s {
		if !unicode.Is(unicode.Mn, r) {
			dropMarks = unicode.In(r, unicode.Latin, unicode.Greek)
		} else if dropMarks {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// letterFold spells out the Latin letters NFD cannot split into a base letter
// and an accent mark, and makes Greek final sigma the ordinary one (ToLower
// leaves "Σ" as "σ" but "ς" as it is).
var letterFold = strings.NewReplacer("ø", "o", "æ", "ae", "ł", "l", "đ", "d", "ß", "ss", "ς", "σ")

// bucketRegionCities maps a dream-region name onto arrival cities and airport
// codes. The profile stores "Iceland", not "Reykjavik".
var bucketRegionCities = map[string][]string{
	"iceland": {"reykjavik", "keflavik", "kef", "rkv"},
	"balkans": {"split", "dubrovnik", "zagreb", "belgrade", "sarajevo", "sofia", "tirana", "skopje", "pristina", "podgorica"},
}
