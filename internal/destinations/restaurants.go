package destinations

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// eatingPlaces are the amenity values a cuisine, diet or name is looked for in.
const eatingPlaces = `[amenity~"^(restaurant|cafe|fast_food|bar|pub|food_court|ice_cream)$"]`

// placeKinds maps words for a kind of place to its amenity value.
var placeKinds = map[string]string{
	"cafe": "cafe", "cafes": "cafe", "café": "cafe", "cafés": "cafe", "coffee": "cafe", "breakfast": "cafe",
	"bar": "bar", "bars": "bar", "pub": "pub", "pubs": "pub", "fast food": "fast_food",
}

// SearchRestaurants lists places to eat near a point from OpenStreetMap,
// nearest first. The query may name a kind of place (cafes), a cuisine (sushi),
// a diet (vegan) or part of a name; empty or "restaurants" means any
// restaurant. It looks within 1 km, then within 5 km when that finds nothing.
// A source that fails gives an error, never an empty list.
func SearchRestaurants(ctx context.Context, lat, lon float64, query string, limit int) ([]models.NearbyPOI, error) {
	filters := restaurantFilters(query)
	for _, radius := range []int{1000, 5000} {
		places, err := fetchPOIs(ctx, func(radius int) string {
			var q strings.Builder
			q.WriteString("[out:json][timeout:10];\n(\n")
			for _, f := range filters {
				fmt.Fprintf(&q, "  nwr(around:%d,%.6f,%.6f)%s;\n", radius, lat, lon, f)
			}
			q.WriteString(");\n" + osmOut)
			return q.String()
		}, radius, lat, lon, "restaurant")
		if err != nil {
			return nil, err
		}
		if len(places) > 0 {
			return places[:min(len(places), max(limit, 1))], nil
		}
	}
	return []models.NearbyPOI{}, nil
}

// restaurantFilters turns a query into Overpass tag filters; a place matches
// when any of them does.
func restaurantFilters(query string) []string {
	// Only letters, digits, spaces and apostrophes reach the Overpass query.
	clean := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		if r == '\'' || r == '’' {
			return '\''
		}
		return ' '
	}, query)
	var words []string
	for _, w := range strings.Fields(clean) {
		w = strings.Trim(w, "'")
		if w != "" && w != "restaurant" && w != "restaurants" {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return []string{"[amenity=restaurant]"}
	}
	if kind := placeKinds[strings.Join(words, " ")]; kind != "" {
		return []string{"[amenity=" + kind + "]"}
	}
	// The map writes either apostrophe.
	pattern := strings.ReplaceAll(strings.Join(words, "[ _-]"), "'", "('|’)")
	return []string{
		eatingPlaces + `[cuisine~"` + pattern + `",i]`,
		eatingPlaces + `[name~"` + pattern + `",i]`,
		eatingPlaces + `["diet:` + strings.ReplaceAll(strings.Join(words, "_"), "'", "") + `"~"^(yes|only)$"]`,
	}
}
