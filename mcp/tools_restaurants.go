package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/credits"
	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// --- search_restaurants tool ---

func searchRestaurantsTool() ToolDef {
	return ToolDef{
		Name:        "search_restaurants",
		Title:       "Restaurant Search",
		Description: "List restaurants, cafes and bars near a place, nearest first, from OpenStreetMap. Returns name, cuisine, opening hours, website and distance; no ratings. No API key required.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"location": {Type: "string", Description: "City or place name (e.g., Helsinki, Barcelona, Shibuya Tokyo)"},
				"query":    {Type: "string", Description: "Optional cuisine, diet, kind of place or part of a name (e.g., italian, vegan, cafes)"},
				"limit":    {Type: "integer", Description: "Maximum number of results (default: 10, max: 20)"},
			},
			Required: []string{"location"},
		},
		OutputSchema: restaurantSearchOutputSchema(),
		Annotations: &ToolAnnotations{
			Title:          "Restaurant Search",
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  true,
		},
	}
}

func restaurantSearchOutputSchema() interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"success":  schemaBool(),
			"location": schemaString(),
			"count":    schemaInt(),
			"restaurants": schemaArray(map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name":          schemaString(),
					"type":          schemaString(),
					"cuisine":       schemaString(),
					"opening_hours": schemaString(),
					"phone":         schemaString(),
					"website":       schemaString(),
					"distance_m":    schemaInt(),
					"lat":           schemaNum(),
					"lon":           schemaNum(),
				},
			}),
			"error":       schemaString(),
			"attribution": schemaString(),
		},
		"required": []string{"success", "count"},
	}
}

func handleSearchRestaurants(ctx context.Context, args map[string]any, elicit ElicitFunc, sampling SamplingFunc, progress ProgressFunc) ([]ContentBlock, interface{}, error) {
	location := argString(args, "location")
	if location == "" {
		return nil, nil, fmt.Errorf("location is required")
	}

	query := argString(args, "query")

	limit := argInt(args, "limit", 10)
	if limit <= 0 {
		limit = 10
	}
	if limit > 20 {
		limit = 20
	}

	// Geocode the location name to coordinates.
	geo, err := destinations.Geocode(ctx, location)
	if err != nil {
		return nil, nil, fmt.Errorf("could not find location %q: %w", location, err)
	}

	places, err := destinations.SearchRestaurants(ctx, geo.Lat, geo.Lon, query, limit)
	if err != nil {
		result := map[string]interface{}{
			"success":     false,
			"location":    location,
			"count":       0,
			"restaurants": []interface{}{},
			"error":       err.Error(),
		}
		summary := fmt.Sprintf("Restaurant search failed for %s: %v", location, err)
		content, buildErr := buildAnnotatedContentBlocks(summary, result)
		if buildErr != nil {
			return nil, nil, buildErr
		}
		return content, result, nil
	}

	result := map[string]interface{}{
		"success":     true,
		"location":    location,
		"count":       len(places),
		"restaurants": places,
		"attribution": credits.Lines(credits.OpenStreetMap),
	}

	summary := restaurantSummary(places, location)
	content, err := buildAnnotatedContentBlocks(summary, result)
	if err != nil {
		return nil, nil, err
	}

	return content, result, nil
}

func restaurantSummary(places []models.NearbyPOI, location string) string {
	if len(places) == 0 {
		return fmt.Sprintf("OpenStreetMap lists no matching place within 5 km of %s.", location)
	}

	parts := []string{
		fmt.Sprintf("The nearest %d places to eat in %s, from OpenStreetMap", len(places), location),
	}

	top := places[0]
	detail := fmt.Sprintf("Nearest: %s, %d m", top.Name, top.Distance)
	if top.Cuisine != "" {
		detail += ", " + top.Cuisine
	}
	parts = append(parts, detail)

	return strings.Join(parts, ". ") + "."
}
