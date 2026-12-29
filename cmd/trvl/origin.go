package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
	"github.com/MikkoParkkola/trvl/internal/travelctx"
)

// resolveCLIOrigin resolves a possibly-omitted CLI origin argument the same
// way across every flight-search command. Precedence: an explicit code or city (or
// the "home" keyword, which routes to the saved home airport) > saved home
// airport > best-effort geo-IP location.
//
// explicit is the raw ORIGIN arg ("" when the user omitted it). noGeo mirrors
// the per-command --no-geo flag / TRVL_NO_GEO env. format gates the human
// notice (suppressed for json). It returns the resolved IATA code, or an
// actionable error when nothing could be determined.
//
// The one-line provenance notice ("from your saved home airport" / "detected
// from your current location") is written to stderr so it never pollutes
// machine-readable stdout.
func resolveCLIOrigin(ctx context.Context, explicit, format string, noGeo bool) (string, error) {
	// "home" falls through to the saved home airport.
	if explicit = strings.TrimSpace(explicit); explicit != "" && !saysHome(explicit) {
		return airportArg("origin", explicit)
	}
	prefs, _ := preferences.Load() //nolint:errcheck // default prefs on error
	tctx := travelctx.Resolve(ctx, prefs, travelctx.Options{
		AllowGeoIP: !noGeo,
	})
	if !tctx.Origin.HasAirport() {
		return "", fmt.Errorf("no origin given and none could be resolved from your preferences or location; pass ORIGIN explicitly or save your home airport with `trvl prefs set home <city or airport>`")
	}
	if format != "json" {
		name := tctx.Origin.City
		if name == "" {
			name = tctx.Origin.Airport
		}
		switch tctx.Origin.Source {
		case travelctx.SourcePrefs:
			_, _ = fmt.Fprintf(os.Stderr, "Origin %s (%s) — from your saved home airport.\n", tctx.Origin.Airport, name)
		case travelctx.SourceGeoIP:
			_, _ = fmt.Fprintf(os.Stderr, "Origin %s (%s) — detected from your current location. Override with an explicit code or --no-geo.\n", tctx.Origin.Airport, name)
		}
	}
	return tctx.Origin.Airport, nil
}

// airportArg turns a typed airport code or city name, or "home" for the saved
// home airport, into the one airport a command can search. what names the
// argument in the error.
func airportArg(what, typed string) (string, error) {
	if saysHome(typed) {
		p, err := savedHome()
		if err != nil {
			return "", fmt.Errorf("invalid %s: %w", what, err)
		}
		typed = p.HomeAirport()
	}
	code, err := models.AirportFor(typed)
	if err != nil {
		return "", fmt.Errorf("invalid %s: %w", what, err)
	}
	return code, nil
}

// routeArgs is airportArg for a command's origin and destination.
func routeArgs(from, to string) (origin, destination string, err error) {
	if origin, err = airportArg("origin", from); err != nil {
		return "", "", err
	}
	destination, err = airportArg("destination", to)
	return origin, destination, err
}

var errNoHome = errors.New("no home airport is saved; save it with `trvl prefs set home <city or airport>`")

func saysHome(typed string) bool { return strings.EqualFold(strings.TrimSpace(typed), "home") }

// savedHome reads the preferences and fails when they name no home airport.
func savedHome() (*preferences.Preferences, error) {
	p, err := preferences.Load()
	if err != nil {
		return nil, fmt.Errorf("read the saved home airport: %w", err)
	}
	if p.HomeAirport() == "" {
		return nil, errNoHome
	}
	return p, nil
}

// cityArg returns a typed city as it is, and for "home" the saved home city or
// else the city of the saved home airport.
func cityArg(typed string) (string, error) {
	if !saysHome(typed) {
		return typed, nil
	}
	p, err := preferences.Load()
	if err != nil {
		return "", fmt.Errorf("read the saved home: %w", err)
	}
	if len(p.HomeCities) > 0 {
		city := strings.TrimSpace(p.HomeCities[0])
		// The airport tells which place it is when the saved name is just its city.
		if city != "" && !strings.EqualFold(city, models.ResolveAirportCity(p.HomeAirport())) {
			return city, nil
		}
	}
	if p.HomeAirport() == "" {
		return "", errNoHome
	}
	airport, ok := models.LookupAirport(p.HomeAirport())
	if !ok || airport.City == "" {
		return "", fmt.Errorf("trvl does not know the city of your home airport %s; name the city", p.HomeAirport())
	}
	return homeCity(airport)
}

// homeCity names the city of an airport so that a search finds that one: with
// its country when the name alone means a city elsewhere: Birmingham is England's,
// so Alabama's becomes "Birmingham, US". Two in one country, such as Portland,
// cannot be told apart that way.
func homeCity(home models.Airport) (string, error) {
	city := models.ResolveAirportCity(home.Code)
	for _, name := range []string{city, city + ", " + home.Country} {
		if !slices.ContainsFunc(models.AirportsInCity(name), func(a models.Airport) bool {
			return !a.Serves(home.Latitude, home.Longitude)
		}) {
			return name, nil
		}
	}
	return "", fmt.Errorf("there are several places called %s in %s; name yours in full, such as %q, instead of home", city, home.Country, "Portland, Maine")
}
