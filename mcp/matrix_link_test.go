package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11550: an eligible search answers with the ITA Matrix link and its
// sentence as response data; the stored provider hint stays as it was.

func matrixSearch(t *testing.T, extra map[string]any) map[string]any {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	out := time.Now().AddDate(0, 2, 0)
	params := map[string]any{
		"origin": "HEL", "destination": "CDG",
		"departure_date": out.Format("2006-01-02"),
		"return_date":    out.AddDate(0, 0, 4).Format("2006-01-02"),
	}
	for k, v := range extra {
		params[k] = v
	}
	orig := dispatchFlightSearchFunc
	t.Cleanup(func() { dispatchFlightSearchFunc = orig })
	dispatchFlightSearchFunc = func(context.Context, map[string]any, string, string, string, flights.SearchOptions) (*models.FlightSearchResult, error) {
		return &models.FlightSearchResult{
			Success: true,
			ProviderStatuses: []models.ProviderStatus{{
				ID: "google_flights", Name: "Google Flights", Status: models.StatusRateLimited,
				FixHint: "open this search in your browser: https://www.google.com/travel/flights", FixHintCode: models.FixHintGoogleRetryLink,
			}},
		}, nil
	}
	_, structured, isErr := callTravel(t, NewServer(), map[string]any{"intent": "search_flights", "params": params})
	if isErr {
		t.Fatal("the search must not be an error")
	}
	result, _ := structured["result"].(map[string]any)
	if result == nil {
		t.Fatalf("no result in %v", structured)
	}
	return result
}

func TestFlightSearchCarriesTheMatrixLinkForProvenSettings(t *testing.T) {
	for name, extra := range map[string]map[string]any{
		"one-way":      {"return_date": ""},
		"business":     {"cabin_class": "business"},
		"non-stop":     {"max_stops": "nonstop"},
		"airport list": {"origin": "HEL,TKU"},
		"two adults":   {"adults": 2},
	} {
		if link, _ := matrixSearch(t, extra)["matrix_url"].(string); link == "" {
			t.Errorf("%s: no matrix_url", name)
		}
	}
}

func TestFlightSearchCarriesTheMatrixLink(t *testing.T) {
	result := matrixSearch(t, nil)
	link, _ := result["matrix_url"].(string)
	if !strings.HasPrefix(link, "https://matrix.itasoftware.com/flights?search=") {
		t.Fatalf("matrix_url = %q", link)
	}
	if note, _ := result["matrix_note"].(string); !strings.Contains(note, "ITA Matrix") {
		t.Errorf("matrix_note = %q", note)
	}
	// The sentence is response data of its own: the provider hint is unchanged.
	statuses, _ := result["provider_statuses"].([]any)
	for _, s := range statuses {
		hint, _ := s.(map[string]any)["fix_hint"].(string)
		if strings.Contains(hint, "ITA Matrix") || strings.Contains(hint, "matrix.itasoftware.com") {
			t.Errorf("the provider hint carries the Matrix link: %q", hint)
		}
	}
}

func TestFlightSearchWithAnUncarriedSettingHasNoMatrixLink(t *testing.T) {
	for name, extra := range map[string]map[string]any{
		"price limit":  {"max_price": 300},
		"first class":  {"cabin_class": "first"},
		"one stop":     {"max_stops": "one_stop"},
		"free bag":     {"checked_bags": 1},
		"layover time": {"min_layover_minutes": 60},
		"layover at":   {"layover_at": []any{"AMS"}},
		"lounge":       {"lounge_required": true},
		"early connex": {"no_early_connection": true},
	} {
		result := matrixSearch(t, extra)
		if _, ok := result["matrix_url"]; ok {
			t.Errorf("%s: matrix_url is present", name)
		}
		if _, ok := result["matrix_note"]; ok {
			t.Errorf("%s: matrix_note is present", name)
		}
	}
}

func TestFlightSearchSchemaDescribesTheMatrixLink(t *testing.T) {
	schema, _ := flightSearchOutputSchema().(map[string]interface{})
	props, _ := schema["properties"].(map[string]interface{})
	for _, key := range []string{"matrix_url", "matrix_note"} {
		if _, ok := props[key]; !ok {
			t.Errorf("the flight output schema lacks %s", key)
		}
	}
}
