package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MikkoParkkola/trvl/internal/credits"
	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/spf13/cobra"
)

var (
	restaurantQuery string
	restaurantLimit int
)

var restaurantsCmd = &cobra.Command{
	Use:   "restaurants PLACE | LAT LON",
	Short: "List restaurants near a place",
	Long:  "List restaurants, cafes and bars near a place, given by name or by coordinates, nearest first. The data comes from OpenStreetMap.",
	Example: `  trvl restaurants Rome
  trvl restaurants 41.38 2.17 --query sushi`,
	Args: cobra.ArbitraryArgs,
	RunE: runRestaurants,
}

func init() {
	restaurantsCmd.Flags().StringVar(&restaurantQuery, "query", "restaurants", "Kind of place, cuisine, diet or part of a name (e.g., cafes, sushi, vegan)")
	restaurantsCmd.Flags().IntVar(&restaurantLimit, "limit", 10, "Maximum number of results (1-20)")
}

func runRestaurants(cmd *cobra.Command, args []string) error {
	lat, lon, err := placeArgs(cmd, args)
	if err != nil {
		return err
	}

	if lat < -90 || lat > 90 {
		return fmt.Errorf("latitude must be between -90 and 90, got %f", lat)
	}
	if lon < -180 || lon > 180 {
		return fmt.Errorf("longitude must be between -180 and 180, got %f", lon)
	}

	if restaurantLimit < 1 {
		restaurantLimit = 1
	}
	if restaurantLimit > 20 {
		restaurantLimit = 20
	}

	ctx, cancel := context.WithTimeout(cmd.Context(), 20*time.Second)
	defer cancel()

	places, err := destinations.SearchRestaurants(ctx, lat, lon, restaurantQuery, restaurantLimit)
	if err != nil {
		return fmt.Errorf("search failed: %w", err)
	}

	credit := credits.Lines(credits.OpenStreetMap)
	if format == "json" {
		return models.FormatJSON(os.Stdout, map[string]any{
			"success": true, "count": len(places), "restaurants": places, "attribution": credit,
		})
	}
	if len(places) == 0 {
		cmd.Printf("OpenStreetMap lists nothing for %q within 5 km.\n", restaurantQuery)
		return nil
	}
	cmd.Printf("The nearest %d for %q:\n\n", len(places), restaurantQuery)
	for i, p := range places {
		cmd.Printf("  %d. %s", i+1, p.Name)
		if p.Cuisine != "" {
			cmd.Printf(" - %s", strings.ReplaceAll(strings.ReplaceAll(p.Cuisine, ";", ", "), "_", " "))
		}
		cmd.Printf(" [%dm]\n", p.Distance)
		if p.Hours != "" {
			cmd.Printf("     %s\n", p.Hours)
		}
	}
	cmd.Printf("\n%s\n", credit)

	return nil
}
