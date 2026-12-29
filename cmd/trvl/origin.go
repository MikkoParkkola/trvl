package main

import (
	"context"
	"fmt"
	"os"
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
	if explicit = strings.TrimSpace(explicit); explicit != "" && !strings.EqualFold(explicit, "home") {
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
	if strings.EqualFold(strings.TrimSpace(typed), "home") {
		p, err := preferences.Load()
		if err != nil {
			return "", fmt.Errorf("read the saved home airport: %w", err)
		}
		if typed = p.HomeAirport(); typed == "" {
			return "", fmt.Errorf("invalid %s: no home airport is saved; save it with `trvl prefs set home <city or airport>`", what)
		}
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
