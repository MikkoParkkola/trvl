package mcp

import (
	"reflect"
	"testing"
)

// MIK-11544 PR 1: the search_dates output schema describes the fare type and
// the booking warning a date row can carry, so an MCP client can tell a
// native round-trip fare from two separate tickets.
func TestDateSearchOutputSchemaHasTheFareType(t *testing.T) {
	schema := dateSearchOutputSchema().(map[string]interface{})
	dates := schema["properties"].(map[string]interface{})["dates"].(map[string]interface{})
	row := dates["items"].(map[string]interface{})["properties"].(map[string]interface{})

	fare, ok := row["fare_type"].(map[string]interface{})
	if !ok {
		t.Fatalf("date row schema has no fare_type: %v", row)
	}
	if got, want := fare["enum"], []string{"round_trip", "split_tickets"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("fare_type enum %v, want %v", got, want)
	}
	for _, field := range []string{"warning", "approximate"} {
		if _, ok := row[field]; !ok {
			t.Fatalf("date row schema has no %s: %v", field, row)
		}
	}
}
