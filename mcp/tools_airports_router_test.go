package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func travelLookup(t *testing.T, s *Server, params map[string]any) ([]ContentBlock, travelSmartResult) {
	t.Helper()
	content, structured, err := s.handleTravel(context.Background(),
		map[string]any{"intent": "lookup_airports", "params": params}, nil, nil, nil)
	if err != nil {
		t.Fatalf("handleTravel: %v", err)
	}
	res, ok := structured.(travelSmartResult)
	if !ok {
		t.Fatalf("structured = %T, want travelSmartResult", structured)
	}
	return content, res
}

// TestTravelRouter_LookupAirports is the public entry point: the travel tool
// with intent lookup_airports and params.query returns BER with coordinates.
func TestTravelRouter_LookupAirports(t *testing.T) {
	s := NewServer()
	_, res := travelLookup(t, s, map[string]any{"query": "Berlin"})
	if res.DispatchedTo != "lookup_airports" {
		t.Fatalf("dispatched to %q, want lookup_airports", res.DispatchedTo)
	}
	got, ok := res.Result.(models.AirportLookupResult)
	if !ok || !got.Success || len(got.Airports) != 1 || got.Airports[0].Code != "BER" || got.Airports[0].Latitude < 52 || got.Airports[0].Latitude > 53 {
		t.Errorf("result = %+v, want BER with Berlin's latitude", res.Result)
	}
}

// TestLookupAirports_EchoRedactsSecrets pins that a URL secret in the query is
// masked in the text, the structured result and the router's echo.
func TestLookupAirports_EchoRedactsSecrets(t *testing.T) {
	s := NewServer()
	content, res := travelLookup(t, s, map[string]any{"query": "https://hooks.slack.com/services/T0/B0/TOPSECRET"})
	raw, _ := json.Marshal(struct {
		C []ContentBlock
		R travelSmartResult
	}{content, res})
	if strings.Contains(string(raw), "TOPSECRET") {
		t.Errorf("secret leaked into output: %s", raw)
	}
}

// TestLookupAirports_IgnoresTripArguments pins that a read-only lookup does
// not fire trip-update notifications, whatever extra arguments come with it.
func TestLookupAirports_IgnoresTripArguments(t *testing.T) {
	s := NewServer()
	var buf bytes.Buffer
	s.notifyWriter = &buf
	s.subsMu.Lock()
	s.subs["trvl://trips/t1"] = true
	s.subs["trvl://trips"] = true
	s.subsMu.Unlock()
	travelLookup(t, s, map[string]any{"query": "Berlin", "trip_id": "t1", "name": "x"})
	if buf.Len() != 0 {
		t.Errorf("lookup emitted a notification: %q", buf.String())
	}
}

func TestTravelRouter_AirportKeywordStillRoutesToTransfers(t *testing.T) {
	// "airport" intents must keep their old routes; only the exact tool name
	// reaches the lookup.
	s := NewServer()
	if target, _ := s.resolveTravelTarget("airports", "", ""); target == "lookup_airports" {
		t.Error(`intent "airports" must not be hijacked into lookup_airports`)
	}
}
