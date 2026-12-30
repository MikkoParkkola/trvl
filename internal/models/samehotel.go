package models

import (
	"html"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Joining one hotel's offers from several sellers. A wrong join shows the price
// of another hotel, which is worse than showing one hotel twice, so every
// doubtful case stays apart.

const (
	sameBuildingMeters = 50.0  // names only similar
	sameNameMeters     = 100.0 // names equal, no street to compare
	sameStreetMeters   = 500.0 // names and street equal, pins far off
)

type likeness int

const (
	otherHotel   likeness = -1 // the two contradict each other
	unknownHotel likeness = 0
	likelyHotel  likeness = 1 // fits, but could fit a neighbor too
	sameHotel    likeness = 2
	sameText     likeness = 3 // name and address written alike
)

// hotelID is what one offer says about which hotel it is.
type hotelID struct {
	name    string // as sellers spell it, normalized
	words   string // the words that tell hotels apart, sorted
	brand   string // sub-brand and tower: what sets apart two hotels in one building
	address string
	street  streetID
	placed  bool // the name holds a word of the address, or is long
	located bool
	lat     float64
	lon     float64
}

type streetID struct {
	known            bool
	numbers          []string // the house number, or a range such as 27-31
	names            []string
	places           []string // words of the other address parts
	directions, kind []string
	postcode         string
}

// groupOffers says for each offer which hotel it belongs to, as an index into
// the hotels in order of first appearance.
func groupOffers(offers []HotelResult) []int {
	ids := make([]hotelID, len(offers))
	order := make([]int, len(offers))
	for i, h := range offers {
		ids[i] = identifyHotel(h)
		order[i] = i
	}
	// The most detailed addresses go first: one that leaves out the house number
	// or "North" could fit several hotels.
	slices.SortStableFunc(order, func(a, b int) int { return ids[b].street.detail() - ids[a].street.detail() })
	var groups [][]int
	for _, i := range order {
		best, group, fits := unknownHotel, -1, 0
		for g, members := range groups {
			switch l := groupLikeness(ids, members, i); {
			case l > best:
				best, group, fits = l, g, 1
			case l == best:
				fits++
			}
		}
		// An offer that fits several hotels equally well stays alone.
		if best > unknownHotel && (fits == 1 || best == sameText) {
			groups[group] = append(groups[group], i)
		} else {
			groups = append(groups, []int{i})
		}
	}
	slices.SortFunc(groups, func(a, b []int) int { return slices.Min(a) - slices.Min(b) })
	hotel := make([]int, len(offers))
	for g, members := range groups {
		for _, i := range members {
			hotel[i] = g
		}
	}
	return hotel
}

// groupLikeness compares an offer with every member: one contradiction keeps
// it out, whatever the others say.
func groupLikeness(ids []hotelID, members []int, offer int) likeness {
	best := unknownHotel
	for _, m := range members {
		l := compareHotels(ids[m], ids[offer])
		if l == otherHotel {
			return otherHotel
		}
		best = max(best, l)
	}
	return best
}

func compareHotels(a, b hotelID) likeness {
	meters := -1.0 // unknown
	if a.located && b.located {
		meters = haversineMeters(a.lat, a.lon, b.lat, b.lon)
	}
	near := func(limit float64) bool { return meters >= 0 && meters <= limit }
	bothStreets := a.street.known && b.street.known
	sameAddress := bothStreets && a.address == b.address
	sameStreet := sameAddress || bothStreets && streetsAgree(a.street, b.street)

	if bothStreets && !sameStreet {
		return otherHotel
	}
	if a.words != b.words {
		if near(sameBuildingMeters) && a.brand == b.brand && NameSimilar(a.name, b.name) {
			return likelyHotel
		}
		if meters >= 0 {
			return otherHotel
		}
		return unknownHotel
	}
	switch {
	case sameAddress:
		return sameText
	case sameStreet && meters > sameStreetMeters:
		return otherHotel
	case sameStreet && len(a.street.numbers) > 0 && len(b.street.numbers) > 0:
		return sameHotel
	case sameStreet:
		if near(sameNameMeters) || meters < 0 && a.placed && b.placed {
			return likelyHotel
		}
		return unknownHotel
	case meters > sameNameMeters:
		return otherHotel
	case near(sameNameMeters), min(len(a.name), len(b.name)) >= 15:
		return likelyHotel
	}
	return unknownHotel
}

func identifyHotel(h HotelResult) hotelID {
	name := " " + normalizeName(plainText(h.Name)) + " "
	for _, owner := range brandSuffixes {
		name = strings.ReplaceAll(name, owner+" ", " ")
	}
	id := hotelID{
		name:    strings.TrimSpace(name),
		address: normalizeAddress(plainText(h.Address)),
		located: h.Lat != 0 || h.Lon != 0,
		lat:     h.Lat,
		lon:     h.Lon,
	}
	all := strings.Fields(name)
	words := slices.DeleteFunc(slices.Clone(all), func(w string) bool { return w == "hotel" || w == "the" || w == "and" })
	if len(words) == 0 {
		words = all
	}
	id.words = sortedWords(words)
	id.brand = subBrand(name)
	id.street = readStreet(h.Address)
	address := strings.Fields(id.address)
	id.placed = len(words) >= 4 || slices.ContainsFunc(words, func(w string) bool {
		return len(w) >= 4 && slices.Contains(address, w)
	})
	return id
}

// plainText undoes web escapes and accents and sets off "&".
func plainText(s string) string {
	return foldAirportText(strings.ReplaceAll(html.UnescapeString(s), "&", " & "))
}

func sortedWords(words []string) string {
	words = slices.Clone(words)
	slices.Sort(words)
	return strings.Join(words, " ")
}

// subBrands tell two hotels of one owner in one building apart.
var subBrands = []string{
	"courtyard", "residence inn", "fairfield", "springhill", "towneplace", "homewood",
	"hampton", "garden inn", "doubletree", "embassy suites", "home2", "holiday inn express",
	"crowne plaza", "staybridge", "candlewood", "hyatt house", "hyatt place", "ibis budget",
	"ibis styles", "adagio access", "aloft", "moxy", "jw marriott", "novotel suites",
	"north", "south", "east", "west", // towers
}

// subBrand takes a name with a space on both sides.
func subBrand(name string) string {
	var found []string
	for _, b := range subBrands {
		if strings.Contains(name, " "+b+" ") {
			found = append(found, b)
		}
	}
	return strings.Join(found, ",")
}

var (
	streetWord = regexp.MustCompile(`\d+/\d+|[\p{L}\p{N}']+`)
	ordinal    = regexp.MustCompile(`^\d+(st|nd|rd|th)$`)

	streetShort = map[string]string{
		"st": "street", "ave": "avenue", "av": "avenue", "blvd": "boulevard", "rd": "road",
		"dr": "drive", "ln": "lane", "hwy": "highway", "pkwy": "parkway", "ctra": "carretera", "str": "strasse",
		"n": "north", "s": "south", "e": "east", "w": "west",
		"ne": "northeast", "nw": "northwest", "se": "southeast", "sw": "southwest",
		"first": "1st", "second": "2nd", "third": "3rd", "fourth": "4th", "fifth": "5th",
		"sixth": "6th", "seventh": "7th", "eighth": "8th", "ninth": "9th", "tenth": "10th",
	}
	streetDirections = []string{"north", "south", "east", "west", "northeast", "northwest", "southeast", "southwest", "nord", "sud"}
	streetKinds      = []string{
		"street", "avenue", "boulevard", "road", "drive", "lane", "highway", "parkway",
		"way", "court", "square", "rue", "calle", "avenida", "carretera", "via", "strasse", "ul",
	}
)

// readStreet reads the first part of an address that is more than a place.
func readStreet(address string) streetID {
	if streetAddress(address) == "" {
		return streetID{}
	}
	var s streetID
	var first string // a long number before the street: postcode or house number
	for part := range strings.SplitSeq(plainText(address), ",") {
		part = strings.TrimSpace(part)
		switch {
		case part == "":
		case !s.known && !strings.ContainsFunc(part, func(r rune) bool { return !unicode.IsDigit(r) }):
			if len(part) >= 4 {
				first = part
			} else {
				s.numbers = append(s.numbers, part) // "10, Quay Street"
			}
		case s.known || placeOnlyPart(part, false):
			for _, w := range streetWord.FindAllString(part, -1) {
				s.places = append(s.places, w)
				if s.postcode == "" && len(w) >= 4 && IsPostcode(w) {
					s.postcode = w
				}
			}
		default:
			s.known = true
			words := streetWord.FindAllString(part, -1)
			for i, w := range words {
				s.add(w, i > 0 && startsWithDigit(words[i-1]))
			}
		}
	}
	if len(s.numbers) == 0 && first != "" {
		s.numbers = []string{first}
	} else if s.postcode == "" {
		s.postcode = first
	}
	return s
}

func (s streetID) detail() int {
	n := 0
	if len(s.numbers) > 0 {
		n += 4
	}
	if len(s.directions) > 0 {
		n += 2
	}
	if len(s.kind) > 0 {
		n++
	}
	return n
}

func startsWithDigit(w string) bool { return unicode.IsDigit(rune(w[0])) && !ordinal.MatchString(w) }

// add files one word of the street line.
func (s *streetID) add(w string, afterNumber bool) {
	if w == "saint" {
		w = "st"
	}
	// "St John Road" and "Dr King Avenue" start with a title, not a street.
	title := len(s.names) == 0 && (w == "st" || w == "dr")
	if long, ok := streetShort[w]; ok && !title {
		w = long
	}
	switch {
	case ordinal.MatchString(w):
	case startsWithDigit(w):
		// Later numbers are units and postcodes.
		if len(s.numbers) == 0 || afterNumber {
			s.numbers = append(s.numbers, w)
		} else if len(w) >= 4 && IsPostcode(w) {
			s.postcode = w
		}
		return
	case len(w) == 1 && afterNumber: // "8 b" is "8b"
		if last := len(s.numbers) - 1; last >= 0 {
			s.numbers[last] += w
		}
		return
	case slices.Contains(streetDirections, w):
		s.directions = append(s.directions, w)
		return
	case slices.Contains(streetKinds, w):
		s.kind = append(s.kind, w)
		return
	case len(w) > 5 && strings.HasSuffix(w, "str"): // "hauptstr" is "hauptstrasse"
		w += "asse"
	}
	s.names = append(s.names, w)
}

// streetsAgree reports that nothing the two streets both state differs.
func streetsAgree(a, b streetID) bool {
	if !sameNames(a.names, b.names, b.places) || !sameNames(b.names, a.names, a.places) || len(a.directions) > 0 && len(b.directions) > 0 && sortedWords(a.directions) != sortedWords(b.directions) || !shareWord(a.kind, b.kind) {
		return false
	}
	if len(a.names) == 0 && len(a.numbers) == 0 {
		return false
	}
	if a.postcode != "" && b.postcode != "" && a.postcode[:3] != b.postcode[:3] {
		return false
	}
	return len(a.numbers) == 0 || len(b.numbers) == 0 ||
		slices.Contains(b.numbers, a.numbers[0]) && slices.Contains(a.numbers, b.numbers[0])
}

// sameNames reports that names holds nothing beyond other but the place: some
// sellers write town and country into the street line.
func sameNames(names, other, places []string) bool {
	var extra []string
	for _, w := range names {
		if !slices.Contains(other, w) && !slices.Contains(places, w) {
			extra = append(extra, w)
		}
	}
	return len(extra) == 0 || IsCountryName(strings.Join(extra, " "))
}

// shareWord is true when either side is silent or both have a word in common.
func shareWord(a, b []string) bool {
	return len(a) == 0 || len(b) == 0 || slices.ContainsFunc(a, func(w string) bool { return slices.Contains(b, w) })
}
