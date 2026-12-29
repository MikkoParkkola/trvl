package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/baggage"
)

// getBaggageRulesTool returns the MCP tool definition for airline baggage rules.
func getBaggageRulesTool() ToolDef {
	return ToolDef{
		Name:        "get_baggage_rules",
		Title:       "Airline Baggage Rules",
		Description: "Look up carry-on and checked baggage allowances for airlines. Covers full-service European carriers (KLM, Finnair, Lufthansa, BA, etc.), Gulf carriers (Emirates, Qatar, Singapore), and low-cost carriers (Ryanair, Wizz Air, easyJet, etc.). Pass an airline code or name for a specific airline, or \"all\" to list all.",
		InputSchema: InputSchema{
			Type: "object",
			Properties: map[string]Property{
				"airline_code":  {Type: "string", Description: "Airline code or name (e.g. KL, FR, Finnair) or \"all\" to list all airlines"},
				"carry_on_only": {Type: "boolean", Description: "When listing all airlines, return only carriers whose cheapest fare includes an overhead cabin bag. Ignored for single-airline lookups."},
			},
			Required: []string{"airline_code"},
		},
		OutputSchema: baggageOutputSchema(),
		Annotations: &ToolAnnotations{
			Title:          "Airline Baggage Rules",
			ReadOnlyHint:   true,
			OpenWorldHint:  false,
			IdempotentHint: true,
		},
	}
}

func baggageOutputSchema() interface{} {
	airlineSchema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"code":                schemaString(),
			"name":                schemaString(),
			"carry_on_max_kg":     schemaNum(),
			"carry_on_dimensions": schemaString(),
			"personal_item":       schemaBool(),
			"small_bag":           schemaString(),
			"cabin_unconfirmed":   schemaBool(),
			"checked_kg":          schemaNum(),
			"checked_on":          schemaString(),
			"checked_included":    schemaInt(),
			"checked_fee_eur":     schemaNum(),
			"overhead_only":       schemaBool(),
			"notes":               schemaString(),
		},
	}
	return map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"airline":  airlineSchema,
			"airlines": schemaArray(airlineSchema),
			"found":    schemaBool(),
		},
	}
}

func handleGetBaggageRules(_ context.Context, args map[string]any, _ ElicitFunc, _ SamplingFunc, _ ProgressFunc) ([]ContentBlock, interface{}, error) {
	code := strings.TrimSpace(argString(args, "airline_code"))

	if strings.EqualFold(code, "all") || code == "" {
		airlines := baggage.All()
		if argBool(args, "carry_on_only", false) {
			filtered := make([]baggage.AirlineBaggage, 0, len(airlines))
			for _, ab := range airlines {
				if !ab.OverheadOnly {
					filtered = append(filtered, ab)
				}
			}
			airlines = filtered
		}
		summary := buildBaggageSummaryAll(airlines)
		type response struct {
			Airlines []baggage.AirlineBaggage `json:"airlines"`
			Found    bool                     `json:"found"`
		}
		resp := response{Airlines: airlines, Found: true}
		content, err := buildAnnotatedContentBlocks(summary, resp)
		if err != nil {
			return nil, nil, err
		}
		return content, resp, nil
	}

	ab, ok := baggage.Find(code)
	type response struct {
		Airline baggage.AirlineBaggage `json:"airline"`
		Found   bool                   `json:"found"`
	}
	resp := response{Airline: ab, Found: ok}

	var summary string
	if ok {
		summary = buildBaggageSummaryOne(ab)
	} else {
		summary = fmt.Sprintf("Airline %q not found in baggage database. Use airline_code=\"all\" to see all available airlines.", code)
	}

	content, err := buildAnnotatedContentBlocks(summary, resp)
	if err != nil {
		return nil, nil, err
	}
	return content, resp, nil
}

func buildBaggageSummaryOne(ab baggage.AirlineBaggage) string {
	var sb strings.Builder
	_, _ = fmt.Fprintf(&sb, "Baggage rules for %s (%s):\n\n", ab.Name, ab.Code)

	for _, line := range ab.Lines() {
		sb.WriteString("  " + line + "\n")
	}
	return sb.String()
}

func buildBaggageSummaryAll(airlines []baggage.AirlineBaggage) string {
	var sb strings.Builder
	_, _ = fmt.Fprintf(&sb, "Baggage rules for %d airlines, cheapest economy fare.\n\n", len(airlines))
	for _, ab := range airlines {
		cabin, checked := ab.Row()
		_, _ = fmt.Fprintf(&sb, "  %s %-22s cabin bag: %s; checked bag: %s\n", ab.Code, ab.Name, cabin, checked)
	}
	return sb.String()
}
