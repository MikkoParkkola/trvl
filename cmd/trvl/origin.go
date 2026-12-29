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
		return "", fmt.Errorf("no origin given and none could be resolved from your preferences or location; pass ORIGIN explicitly or set a home airport via `trvl prefs`")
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

// airportArg turns a typed airport code or city name into the one airport a
// command can search. A city with several airports is refused with its list,
// because these commands price a single airport and the choice changes the
// fare. what names the argument in the error.
func airportArg(what, typed string) (string, error) {
	typed = strings.TrimSpace(typed)
	if models.IsAirportToken(typed) {
		return strings.ToUpper(typed), nil
	}
	codes := models.ResolveCityToAirports(typed)
	switch len(codes) {
	case 0:
		return "", fmt.Errorf("invalid %s: %w", what, models.UnresolvedPlace(typed))
	case 1:
		return codes[0], nil
	}
	names := make([]string, len(codes))
	for i, code := range codes {
		names[i] = code
		if a, ok := models.LookupAirport(code); ok {
			names[i] += " (" + a.Name + ")"
		}
	}
	return "", fmt.Errorf("invalid %s: %q has several airports; pass one of them: %s", what, typed, strings.Join(names, ", "))
}

// routeArgs is airportArg for a command's origin and destination.
func routeArgs(from, to string) (origin, destination string, err error) {
	if origin, err = airportArg("origin", from); err != nil {
		return "", "", err
	}
	destination, err = airportArg("destination", to)
	return origin, destination, err
}
