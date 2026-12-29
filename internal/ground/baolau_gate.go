package ground

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/nominatim"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// baolauRegion is the eight countries Baolau's own instructions name.
var baolauRegion = map[string]bool{"JP": true, "CN": true, "VN": true, "TH": true, "LA": true, "MY": true, "KH": true, "MM": true}

// baolauCrossBorder lists the land-border pairs Baolau sells beyond domestic
// trips. Japan is domestic only. Keys are sorted "AA-BB".
var baolauCrossBorder = map[string]bool{
	"CN-VN": true, "CN-LA": true, "CN-MM": true, "LA-VN": true, "LA-TH": true,
	"MY-TH": true, "MM-TH": true, "KH-TH": true, "KH-VN": true, "KH-LA": true,
}

func baolauPairServed(a, b string) bool {
	if !baolauRegion[a] || !baolauRegion[b] {
		return false
	}
	if a == b {
		return true
	}
	if a > b {
		a, b = b, a
	}
	return baolauCrossBorder[a+"-"+b]
}

// baolauPlace is where a typed name is: its country and the town name Baolau
// receives in place of the typed text.
type baolauPlace struct {
	Country string
	City    string
}

// baolauPlaceLookup resolves a name the airport table does not know through the
// shared place lookup (one cache and one request per name across sources). A
// var so tests answer it offline.
var baolauPlaceLookup = func(ctx context.Context, name string) (baolauPlace, error) {
	p, err := nominatim.Lookup(ctx, name)
	if err != nil {
		return baolauPlace{}, err
	}
	// Town level only: never the road, house number, suburb, or a county that
	// could name a different place.
	for _, k := range []string{"city", "town", "municipality", "village"} {
		if c := strings.TrimSpace(p.Address[k]); c != "" {
			return baolauPlace{Country: p.CountryCode, City: c}, nil
		}
	}
	return baolauPlace{Country: p.CountryCode}, nil
}

// baolauTablePlace places a name by the airport table. known is false when the
// table has no row for it; an ambiguous name (rows in several countries) is
// known with no country, so it is never asked.
func baolauTablePlace(name string) (p baolauPlace, known bool) {
	airports := models.AirportsInCity(name)
	if len(airports) == 0 {
		return baolauPlace{}, false
	}
	want := preferences.Fold(name)
	for _, a := range airports {
		if a.Country != airports[0].Country {
			return baolauPlace{}, true
		}
		// "Hanoi (Soc Son)": the town without the district.
		city, _, _ := strings.Cut(a.City, " (")
		if preferences.Fold(city) == want && len(city) != len(name) {
			city = name // "Hue" as typed: Baolau is asked without the accents of "Huế"
		}
		if p.City == "" || preferences.Fold(city) == want {
			p.City = city
		}
	}
	p.Country = airports[0].Country
	return p, true
}

func hasDigit(s string) bool { return strings.IndexFunc(s, unicode.IsDigit) >= 0 }

// baolauGate decides whether Baolau is asked and returns the town names it
// receives. Not served (models.ErrNotApplicable): a place outside the region,
// an ambiguous name, a typed text with a digit, or a pair Baolau does not
// sell. A failed or countryless lookup is unanswered (errPlaceLookup), never
// "not served". The table runs on both ends before any lookup.
func baolauGate(ctx context.Context, from, to string) (string, string, error) {
	ends := [2]string{from, to}
	var places [2]baolauPlace
	var known [2]bool
	for i, name := range ends {
		places[i], known[i] = baolauTablePlace(name)
		if known[i] && !baolauRegion[places[i].Country] {
			return "", "", fmt.Errorf("baolau: %q is outside its region: %w", name, models.ErrNotApplicable)
		}
	}
	if known[0] && known[1] && !baolauPairServed(places[0].Country, places[1].Country) {
		return "", "", fmt.Errorf("baolau: pair not sold: %w", models.ErrNotApplicable)
	}
	for i, name := range ends {
		if known[i] {
			continue
		}
		// A digit means a street address: it never reaches the lookup from here.
		if hasDigit(name) {
			return "", "", fmt.Errorf("baolau: not a town name: %w", models.ErrNotApplicable)
		}
	}
	for i, name := range ends {
		if known[i] {
			continue
		}
		p, err := baolauPlaceLookup(ctx, name)
		if err != nil {
			return "", "", fmt.Errorf("%w: %s: %w", errPlaceLookup, name, err)
		}
		if p.Country == "" || p.City == "" {
			return "", "", fmt.Errorf("%w: %s: no country or town found", errPlaceLookup, name)
		}
		places[i] = p
	}
	if !baolauPairServed(places[0].Country, places[1].Country) {
		return "", "", fmt.Errorf("baolau: pair not sold: %w", models.ErrNotApplicable)
	}
	return places[0].City, places[1].City, nil
}
