package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// An agent that asks for SNCF by name learns it is blocked, without trvl
// sending SNCF a request (#884).
func TestSearchGroundExplicitSNCFReportsBlocked(t *testing.T) {
	date := time.Now().AddDate(0, 0, 14).Format("2006-01-02")
	_, structured, err := handleSearchGround(context.Background(), map[string]any{
		"from": "Paris", "to": "Lyon", "date": date, "provider": "sncf",
	}, nil, nil, nil)
	if err != nil {
		t.Fatalf("handleSearchGround: %v", err)
	}
	raw, err := json.Marshal(structured)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	out := string(raw)
	for _, want := range []string{`"id":"sncf"`, `"status":"disabled"`, `"reason":"blocked"`, "DataDome"} {
		if !strings.Contains(out, want) {
			t.Fatalf("structured result lacks %s: %s", want, out)
		}
	}
}
