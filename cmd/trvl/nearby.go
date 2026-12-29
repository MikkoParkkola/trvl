package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/spf13/cobra"
)

func nearbyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "nearby PLACE | LAT LON",
		Short: "Find nearby points of interest",
		Long: `Find restaurants, cafes, attractions, pharmacies, and more near a location
using OpenStreetMap. Optionally enriched with Foursquare ratings when
FOURSQUARE_API_KEY is set.

Examples:
  trvl nearby Rome
  trvl nearby "Sagrada Familia, Barcelona" --category cafe
  trvl nearby 41.38 2.17 --category restaurant
  trvl nearby 41.38 2.17 --category all --radius 1000
  trvl nearby 35.68 139.76 --format json
  trvl nearby "28.731,-13.867" --category all --radius 5000`,
		Args: cobra.ArbitraryArgs,
		RunE: runNearby,
	}

	cmd.Flags().String("category", "all", "POI category (restaurant, cafe, bar, pharmacy, atm, museum, attraction, all)")
	cmd.Flags().Int("radius", 500, "Search radius in meters (max 5000)")

	return cmd
}

func runNearby(cmd *cobra.Command, args []string) error {
	lat, lon, err := placeArgs(cmd, args)
	if err != nil {
		return err
	}

	category, _ := cmd.Flags().GetString("category")
	radius, _ := cmd.Flags().GetInt("radius")
	format, _ := cmd.Flags().GetString("format")

	ctx, cancel := context.WithTimeout(cmd.Context(), 20*time.Second)
	defer cancel()

	result, err := destinations.GetNearbyPlaces(ctx, lat, lon, radius, category)
	if err != nil {
		return fmt.Errorf("nearby places: %w", err)
	}

	if format == "json" {
		return models.FormatJSON(os.Stdout, result)
	}

	return formatNearbyCard(result)
}

func formatNearbyCard(result *destinations.NearbyResult) error {
	if result.Error != "" {
		_, _ = fmt.Fprintf(os.Stderr, "Some sources failed: %s\n", result.Error)
	}
	if len(result.POIs)+len(result.RatedPlaces)+len(result.Attractions) == 0 {
		fmt.Println("\n  No nearby places found.")
		return nil
	}

	if len(result.POIs) > 0 {
		fmt.Printf("\n  NEARBY PLACES (%d found)\n", len(result.POIs))
		headers := []string{"Name", "Type", "Distance", "Cuisine", "Hours"}
		rows := make([][]string, 0, len(result.POIs))
		for _, p := range result.POIs {
			rows = append(rows, []string{
				truncate(p.Name, 30),
				p.Type,
				fmt.Sprintf("%dm", p.Distance),
				p.Cuisine,
				truncate(p.Hours, 20),
			})
		}
		fmt.Print("  ")
		models.FormatTable(os.Stdout, headers, rows)
		fmt.Println()
	}

	if len(result.RatedPlaces) > 0 {
		fmt.Printf("  TOP RATED (%d found)\n", len(result.RatedPlaces))
		headers := []string{"Name", "Rating", "Category", "Price", "Distance"}
		rows := make([][]string, 0, len(result.RatedPlaces))
		for _, p := range result.RatedPlaces {
			priceStr := ""
			for i := 0; i < p.PriceLevel; i++ {
				priceStr += "$"
			}
			rows = append(rows, []string{
				truncate(p.Name, 30),
				fmt.Sprintf("%.1f/10", p.Rating),
				p.Category,
				priceStr,
				fmt.Sprintf("%dm", p.Distance),
			})
		}
		fmt.Print("  ")
		models.FormatTable(os.Stdout, headers, rows)
		fmt.Println()
	}

	if len(result.Attractions) > 0 {
		fmt.Printf("  ATTRACTIONS (%d found)\n", len(result.Attractions))
		headers := []string{"Name", "Type", "Distance"}
		rows := make([][]string, 0, len(result.Attractions))
		for _, a := range result.Attractions {
			rows = append(rows, []string{
				truncate(a.Name, 40),
				a.Kind,
				fmt.Sprintf("%dm", a.Distance),
			})
		}
		fmt.Print("  ")
		models.FormatTable(os.Stdout, headers, rows)
		fmt.Println()
	}

	if result.Attribution != "" {
		fmt.Println("  " + result.Attribution)
	}
	return nil
}

// geocodePlace finds a place by name; tests replace it.
var geocodePlace = destinations.Geocode

// placeArgs reads the arguments as coordinates when they are numbers, or when
// one has a decimal point ("41.38 east" is a mistake, "Route 66" a place).
// Anything else is the name of a place. It says on stderr which place a name was
// taken for, because several places can share one.
func placeArgs(cmd *cobra.Command, args []string) (lat, lon float64, err error) {
	name, err := placeArg(strings.TrimSpace(strings.Join(args, " ")))
	if err != nil {
		return 0, 0, err
	}
	if name == "" {
		return 0, 0, fmt.Errorf("name a place, or give its latitude and longitude")
	}
	fields := args
	if len(args) == 1 {
		fields = strings.Split(args[0], ",")
	}
	isName := func(s string) bool { return !isNumber(s) }
	isDecimal := func(s string) bool { return isNumber(s) && strings.Contains(s, ".") }
	if len(fields) <= 2 && (!slices.ContainsFunc(fields, isName) || slices.ContainsFunc(fields, isDecimal)) {
		return parseLatLonArgs(args)
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 20*time.Second)
	defer cancel()
	place, err := geocodePlace(ctx, name)
	if err != nil {
		return 0, 0, fmt.Errorf("find %q: %w", name, err)
	}
	_, _ = fmt.Fprintf(os.Stderr, "Near %s\n", place.DisplayName)
	return place.Lat, place.Lon, nil
}

// isNumber also asks for a digit: Nan is a town, and ParseFloat reads it.
func isNumber(s string) bool {
	_, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil && strings.ContainsAny(s, "0123456789")
}

// parseLatLonArgs accepts either 1 arg ("lat,lon") or 2 args ("lat" "lon").
// This allows negative longitudes (e.g. "-13.867") to be used without cobra
// misinterpreting them as flags.
func parseLatLonArgs(args []string) (lat, lon float64, err error) {
	if len(args) == 1 {
		parts := strings.Split(args[0], ",")
		if len(parts) != 2 {
			return 0, 0, fmt.Errorf("expected 1 arg as \"lat,lon\" or 2 args as \"lat lon\", got %d parts", len(parts))
		}
		lat, e := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		if e != nil {
			return 0, 0, fmt.Errorf("invalid latitude %q: %w", parts[0], e)
		}
		lon, e = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if e != nil {
			return 0, 0, fmt.Errorf("invalid longitude %q: %w", parts[1], e)
		}
		return lat, lon, nil
	}
	if len(args) == 2 {
		lat, e := strconv.ParseFloat(args[0], 64)
		if e != nil {
			return 0, 0, fmt.Errorf("invalid latitude: %w", e)
		}
		lon, e = strconv.ParseFloat(args[1], 64)
		if e != nil {
			return 0, 0, fmt.Errorf("invalid longitude: %w", e)
		}
		return lat, lon, nil
	}
	return 0, 0, fmt.Errorf("expected 1 or 2 arguments, got %d", len(args))
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}
