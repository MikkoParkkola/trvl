package providers

import (
	"encoding/base64"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// stayNights counts the nights between two dates, at least 1.
func stayNights(from, to string) int {
	start, errStart := models.ParseDate(from)
	end, errEnd := models.ParseDate(to)
	if errStart != nil || errEnd != nil {
		return 1
	}
	return max(1, int(end.Sub(start).Hours()/24))
}

// searchVars builds the ${var} substitutions every provider request starts
// from, and returns the number of nights. Search and the test_provider
// diagnostic share it; the diagnostic passes no bounds, so it always uses the
// fixed box around the centre.
func searchVars(location string, lat, lon float64, checkin, checkout, currency string, guests int, filters *HotelFilterParams) (map[string]string, int) {
	nights := stayNights(checkin, checkout)
	var bounds *Bounds
	place := location
	if filters != nil {
		bounds = filters.Bounds
		if filters.Place != "" {
			place = filters.Place
		}
	}
	box := searchBox(lat, lon, bounds)
	coord := func(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }
	vars := map[string]string{
		"${location}":      location,
		"${location_slug}": locationSlug(place),
		"${checkin}":       checkin,
		"${checkout}":      checkout,
		"${num_nights}":    strconv.Itoa(nights),
		"${guests}":        strconv.Itoa(guests),
		"${currency}":      currency,
	}
	for name, v := range map[string]float64{
		"lat": lat, "lon": lon,
		"ne_lat": box.North, "ne_lon": box.East,
		"sw_lat": box.South, "sw_lon": box.West,
	} {
		vars["${"+name+"}"] = coord(v)
	}
	return vars, nights
}

// searchBox is the map area sent to providers that take one. The geocoded
// extent is used where it reaches past the fixed box around the centre, so
// big cities are searched whole while small towns keep at least the fixed
// box; each side is capped so a region-sized hit stays local.
func searchBox(lat, lon float64, b *Bounds) Bounds {
	box := Bounds{
		South: lat - boundingBoxOffset, North: lat + boundingBoxOffset,
		West: lon - boundingBoxOffset, East: lon + boundingBoxOffset,
	}
	if b != nil && b.South < b.North && b.West < b.East {
		box.South = math.Max(math.Min(box.South, b.South), lat-maxBoundingBoxHalfSpan)
		box.North = math.Min(math.Max(box.North, b.North), lat+maxBoundingBoxHalfSpan)
		box.West = math.Max(math.Min(box.West, b.West), lon-maxBoundingBoxHalfSpan)
		box.East = math.Min(math.Max(box.East, b.East), lon+maxBoundingBoxHalfSpan)
	}
	box.South, box.North = math.Max(box.South, -90), math.Min(box.North, 90)
	box.West, box.East = math.Max(box.West, -180), math.Min(box.East, 180)
	return box
}

var slugCommaRE = regexp.MustCompile(`\s*,\s*`)

// locationSlug turns "Lisbon, Portugal" into the "Lisbon--Portugal" path
// segment Airbnb's search pages use.
func locationSlug(location string) string {
	s := slugCommaRE.ReplaceAllString(strings.TrimSpace(location), "--")
	s = strings.Join(strings.Fields(s), "-")
	return url.PathEscape(s)
}

// Airbnb price lines come in three shapes: a plain price, a discounted price
// next to the original, or the same two inside orderedComponents. The current
// amount is the first present of these.
var airbnbPricePaths = []string{
	"structuredDisplayPrice.primaryLine.discountedPrice",
	"structuredDisplayPrice.primaryLine.price",
	"structuredDisplayPrice.primaryLine.orderedComponents.discountedPrice",
	"structuredDisplayPrice.primaryLine.orderedComponents.price",
}

// normalizeAirbnbListing fixes what generic mapping cannot: the listing
// number hidden in a base64 id, the room URL built from it, and a stay total
// or monthly rate turned into the nightly price other sources report. Run it before the
// result's price source is recorded: the headline price is read back from
// that source later.
func normalizeAirbnbListing(item any, h *models.HotelResult, nights int) {
	if id := airbnbListingNumber(h.HotelID); id != "" {
		h.HotelID = id
		if h.BookingURL == "" {
			h.BookingURL = "https://www.airbnb.com/rooms/" + id
		}
	}
	for _, path := range airbnbPricePaths {
		s, _ := jsonPath(item, path).(string)
		if s == "" {
			continue
		}
		h.Price = toFloat64(s)
		if code := extractCurrencyCode(s); code != "" {
			h.Currency = code
		}
		break
	}
	// displayPriceStyle is not translated, unlike the "total" qualifier.
	style, _ := jsonPath(item, "structuredDisplayPrice.displayPriceStyle").(string)
	qualifier, _ := jsonPath(item, "structuredDisplayPrice.primaryLine.qualifier").(string)
	// From 28 nights Airbnb quotes a monthly rate instead; the nightly
	// equivalent is spread over the average month (365/12 days). The display
	// style decides first, so a listing is converted at most once.
	switch {
	case style == "MONTHLY" || (qualifier == "monthly" && !strings.Contains(style, "TOTAL")):
		h.Price = h.Price * 12 / 365
	case (strings.Contains(style, "TOTAL") || qualifier == "total") && nights > 1:
		h.Price /= float64(nights)
	}
}

// airbnbListingNumber returns the numeric listing id: the id itself when it
// is a number, or the digits inside base64("DemandStayListing:<n>"). Anything
// else returns "", so no room URL is built from an opaque value.
func airbnbListingNumber(id string) string {
	if isDigits(id) {
		return id
	}
	raw, err := base64.StdEncoding.DecodeString(id)
	if err != nil {
		return ""
	}
	kind, n, ok := strings.Cut(string(raw), ":")
	if !ok || kind != "DemandStayListing" || !isDigits(n) {
		return ""
	}
	return n
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
