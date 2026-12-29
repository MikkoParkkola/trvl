package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/lounges"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// --- Output schema ---

func loungeSearchOutputSchema() interface{} {
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"success": schemaBool(),
			"airport": schemaString(),
			"count":   schemaInt(),
			"lounges": schemaArray(map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"name":            schemaString(),
					"airport":         schemaString(),
					"terminal":        schemaString(),
					"cards":           schemaStringArray(),
					"open_hours":      schemaString(),
					"accessible_with": schemaStringArrayDesc("The user's own cards whose programme lists the lounge; entry can still be refused or cost extra"),
				},
				"required": []string{"name", "airport"},
			}),
			"other_places": schemaInt(),
			"source":       schemaString(),
			"read_at":      schemaString(),
			"note":         schemaString(),
		},
		"required": []string{"success", "count"},
	}
}

// --- Tool definition ---

func searchLoungesTool() ToolDef {
	return ToolDef{
		Name:  "search_lounges",
		Title: "Search Airport Lounges",
		Description: "Find the lounges Priority Pass lists at an airport, read from its own page: name, " +
			"terminal, opening hours, source and time read. Lounges the user's saved Priority Pass " +
			"is listed for are marked. Airline and card-company lounges are not covered; say so " +
			"instead of naming one from memory.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"airport": {
					Type:        "string",
					Description: "Airport IATA code (e.g. HEL, LHR, JFK)",
				},
			},
			Required: []string{"airport"},
		},
		OutputSchema: loungeSearchOutputSchema(),
		Annotations: &ToolAnnotations{
			Title:          "Search Airport Lounges",
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  true,
		},
	}
}

// --- Handler ---

// searchLoungesFunc is a package seam so tests can avoid the live Priority Pass API.
var searchLoungesFunc = lounges.SearchLounges

func handleSearchLounges(ctx context.Context, args map[string]any, elicit ElicitFunc, sampling SamplingFunc, progress ProgressFunc) ([]ContentBlock, interface{}, error) {
	airport := strings.ToUpper(strings.TrimSpace(argString(args, "airport")))

	if airport == "" {
		return nil, nil, fmt.Errorf("airport is required")
	}
	if err := models.ValidateIATA(airport); err != nil {
		return nil, nil, fmt.Errorf("invalid airport: %w", err)
	}

	result, err := searchLoungesFunc(ctx, airport)
	if err != nil {
		return nil, nil, fmt.Errorf("lounge search: %w", err)
	}

	// Annotate with user's lounge cards and frequent flyer status.
	prefs, _ := preferences.Load()
	if prefs != nil {
		lounges.AnnotateAccess(result, prefs.LoungeCards)
	}

	summary := loungeSummary(result)
	content, err := buildAnnotatedContentBlocks(summary, result)
	if err != nil {
		return nil, nil, err
	}

	return content, result, nil
}

func loungeSummary(result *lounges.SearchResult) string {
	summary := fmt.Sprintf("Priority Pass lists %d lounge(s) at %s", result.Count, result.Airport)
	if !result.ReadAt.IsZero() {
		summary += ", read " + result.ReadAt.Format("2006-01-02 15:04") + " from " + result.Source
	}
	return summary + ". " + lounges.NotCovered
}
