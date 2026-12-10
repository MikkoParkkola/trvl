package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestLookupAirportsTool_ReadOnlyAndNotAdvertisedAsAlias(t *testing.T) {
	tool := lookupAirportsTool()
	if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
		t.Error("lookup_airports must be read-only")
	}
	if !nonAliasCapabilities["lookup_airports"] {
		t.Error("lookup_airports must not count as a legacy alias")
	}
}

func TestHandleLookupAirports_MissSuggests(t *testing.T) {
	content, _, err := handleLookupAirports(context.Background(), map[string]any{"query": "Berlim"}, nil, nil, nil)
	if err != nil || len(content) == 0 || !strings.Contains(content[0].Text, "Did you mean: berlin") {
		t.Errorf("content %+v, err %v; want a berlin suggestion in the summary", content, err)
	}
}

func TestHandleLookupAirports(t *testing.T) {
	_, structured, err := handleLookupAirports(context.Background(), map[string]any{"query": "Berlin"}, nil, nil, nil)
	if err != nil {
		t.Fatalf("handleLookupAirports: %v", err)
	}
	raw, _ := json.Marshal(structured)
	var got models.AirportLookupResult
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.Success || got.Count != 1 || got.Airports[0].Code != "BER" || got.Airports[0].Latitude < 52 || got.Airports[0].Latitude > 53 {
		t.Errorf("result = %+v, want BER with Berlin's latitude", got)
	}

	if _, _, err := handleLookupAirports(context.Background(), map[string]any{}, nil, nil, nil); err == nil {
		t.Error("empty query: want an error")
	}
	_, structured, err = handleLookupAirports(context.Background(), map[string]any{"query": "Atlantis"}, nil, nil, nil)
	if err != nil || structured.(models.AirportLookupResult).Success {
		t.Errorf("Atlantis: err %v, result %+v; want success false", err, structured)
	}
}
