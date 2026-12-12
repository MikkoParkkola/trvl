package mcp

import (
	"strings"
	"testing"
)

// MIK-11198 round 1: descriptions name the zone, and the watch_price alias is
// declared.

// Every tool with a date property says relative dates use the server's zone,
// and so does the router tool.
func TestDescriptionsNameTheServerTimeZone(t *testing.T) {
	s := NewServer()
	checked := 0
	for name, def := range s.toolDefs {
		dated := name == "travel"
		for _, p := range def.InputSchema.Properties {
			if p.Type == "string" && strings.Contains(p.Description, "YYYY-MM-DD") {
				dated = true
			}
		}
		if !dated {
			continue
		}
		checked++
		if !strings.Contains(def.Description, "server's time zone") {
			t.Errorf("%s: description does not say relative dates resolve in the server's time zone", name)
		}
	}
	if checked < 5 {
		t.Errorf("only %d dated tools found; the check is not looking at the registry", checked)
	}
}

// depart_date is a deprecated alias of date on watch_price. The handler reads
// it, so the schema declares it and it resolves like a date.
func TestWatchPriceDepartDateAliasIsDeclaredAndResolved(t *testing.T) {
	def := NewServer().toolDefs["watch_price"]
	p, ok := def.InputSchema.Properties["depart_date"]
	if !ok {
		t.Fatal("watch_price does not declare depart_date")
	}
	if !strings.Contains(p.Description, "YYYY-MM-DD") || !strings.Contains(strings.ToLower(p.Description), "deprecated") {
		t.Errorf("depart_date description = %q, want the date marker and the word deprecated", p.Description)
	}
	out, _ := resolveDateArgs(def, map[string]any{"depart_date": "tomorrow", "date": "2026-12-20"}, fixedClock())
	if out["depart_date"] != "2026-12-13" {
		t.Errorf("depart_date = %v, want 2026-12-13", out["depart_date"])
	}
	if out["date"] != "2026-12-20" {
		t.Errorf("date = %v: an ISO date must be left alone, and it keeps precedence", out["date"])
	}
}
