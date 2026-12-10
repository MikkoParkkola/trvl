package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// lookupAirportsTool is the read-only, offline airport lookup: city (or IATA
// code) in, airports with coordinates out. Like travel_nudges it is a smart
// capability reachable through the travel router and direct tools/call, kept
// out of the advertised legacy surface (see registerTools in tools.go).
func lookupAirportsTool() ToolDef {
	return ToolDef{
		Name:  "lookup_airports",
		Title: "Look Up Airports",
		Description: "Find the airports that serve a city, or look one up by IATA code. " +
			"Returns IATA code, name, city, country and latitude/longitude for each airport. " +
			"Works offline; use it to turn a city name into airport codes for flight or ground searches. " +
			"Through the travel tool: intent \"lookup_airports\", params {\"query\": \"Berlin\"}.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"query": {
					Type:        "string",
					Description: "City name (e.g. Berlin, London) or IATA code (e.g. BER)",
				},
			},
			Required: []string{"query"},
		},
		OutputSchema: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"success":     schemaBool(),
				"query":       schemaString(),
				"count":       schemaInt(),
				"suggestions": schemaStringArrayDesc("Similar known city names, present only when nothing matched"),
				"airports": schemaArray(map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"code":      schemaString(),
						"name":      schemaString(),
						"city":      schemaString(),
						"country":   schemaString(),
						"latitude":  map[string]interface{}{"type": "number"},
						"longitude": map[string]interface{}{"type": "number"},
					},
					"required": []string{"code", "latitude", "longitude"},
				}),
			},
			"required": []string{"success", "count"},
		},
		Annotations: &ToolAnnotations{
			Title:          "Look Up Airports",
			ReadOnlyHint:   true,
			IdempotentHint: true,
		},
	}
}

func handleLookupAirports(_ context.Context, args map[string]any, _ ElicitFunc, _ SamplingFunc, _ ProgressFunc) ([]ContentBlock, interface{}, error) {
	query := strings.TrimSpace(argString(args, "query"))
	if query == "" {
		return nil, nil, fmt.Errorf("query is required")
	}
	result := models.LookupAirports(query)
	// The query comes from the caller and is echoed back, so mask URL secrets
	// the way the router does before it reaches output.
	result.Query = redactSecretsInText(sanitizeProviderText(result.Query))

	summary := fmt.Sprintf("No airports found for %q.", result.Query)
	if len(result.Suggestions) > 0 {
		summary += " Did you mean: " + strings.Join(result.Suggestions, ", ") + "?"
	}
	if result.Success {
		parts := make([]string, 0, result.Count)
		for _, a := range result.Airports {
			parts = append(parts, fmt.Sprintf("%s (%s, %.4f, %.4f)", a.Code, a.Name, a.Latitude, a.Longitude))
		}
		summary = fmt.Sprintf("%d airport(s) for %q: %s.", result.Count, result.Query, strings.Join(parts, "; "))
	}
	content, err := buildAnnotatedContentBlocks(summary, result)
	if err != nil {
		return nil, nil, err
	}
	return content, result, nil
}
