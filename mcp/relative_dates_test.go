package mcp

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// MIK-11198: a tool argument whose schema description names the ISO date format
// accepts today and tomorrow. They are rewritten at the two places a call reaches
// a handler, tools/call (handleToolsCall) and the travel router (handleTravel),
// so direct calls and routed calls both get ISO dates, and the handler never
// sees the words.

func TestResolveDateArgsRewritesOnlyDateProperties(t *testing.T) {
	def := ToolDef{InputSchema: InputSchema{Type: "object", Properties: map[string]Property{
		"check_in": {Type: "string", Description: "Check-in date (YYYY-MM-DD)"},
		"city":     {Type: "string", Description: "City name"},
		"nights":   {Type: "integer", Description: "Nights (YYYY-MM-DD is not a number)"},
	}}}
	now := time.Date(2026, 12, 12, 18, 30, 0, 0, time.UTC)
	in := map[string]any{"check_in": " Tomorrow", "city": "today", "nights": 3, "extra": "today"}

	out := resolveDateArgs(def, in, now)
	if out["check_in"] != "2026-12-13" {
		t.Errorf("check_in = %v, want 2026-12-13", out["check_in"])
	}
	if out["city"] != "today" || out["extra"] != "today" || out["nights"] != 3 {
		t.Errorf("a non-date argument changed: %v", out)
	}
	if in["check_in"] != " Tomorrow" {
		t.Error("the caller's argument map was modified")
	}
}

// Through the real dispatch: tools/call on a server, and the travel router.
func TestRelativeDatesReachTheHandlerAsISOThroughDispatch(t *testing.T) {
	s := NewServer()
	var seen map[string]any
	s.toolDefs["zz_date_probe"] = ToolDef{
		Name: "zz_date_probe",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{
			"departure_date": {Type: "string", Description: "Departure date (YYYY-MM-DD)"},
			"label":          {Type: "string", Description: "Free text"},
		}},
	}
	s.handlers["zz_date_probe"] = s.wrapHandler("zz_date_probe", func(_ context.Context, args map[string]any, _ ElicitFunc, _ SamplingFunc, _ ProgressFunc) ([]ContentBlock, interface{}, error) {
		seen = args
		return []ContentBlock{{Type: "text", Text: "ok"}}, map[string]any{"ok": true}, nil
	})

	call := func(name string, args map[string]any) {
		t.Helper()
		seen = nil
		params, _ := json.Marshal(map[string]any{"name": name, "arguments": args})
		resp := s.handleToolsCall(&Request{JSONRPC: "2.0", ID: 1, Method: "tools/call", Params: params})
		if resp.Error != nil {
			t.Fatalf("%s: %v", name, resp.Error)
		}
	}

	call("zz_date_probe", map[string]any{"departure_date": "today", "label": "tomorrow"})
	want := time.Now().Format("2006-01-02")
	if seen["departure_date"] != want {
		t.Errorf("direct call: departure_date = %v, want %s", seen["departure_date"], want)
	}
	if seen["label"] != "tomorrow" {
		t.Errorf("direct call: label = %v, must stay as typed", seen["label"])
	}

	call("travel", map[string]any{"intent": "zz_date_probe", "params": map[string]any{"departure_date": "tomorrow"}})
	wantTomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	if seen == nil || seen["departure_date"] != wantTomorrow {
		t.Errorf("via the travel router: %v, want departure_date %s", seen, wantTomorrow)
	}
}

// The drift test, with a second signal independent of the description marker:
// every string property whose NAME looks like a date must carry the marker in its
// description (so it is rewritten) or sit on notADateProperty with a reason.
var dateLikeProperty = regexp.MustCompile(`(?i)(^|_)(date|depart|return|check_?in|check_?out|start|end|until|window|when|day)`)

// Key: tool name + "." + property name.
var notADateProperty = map[string]string{
	"add_trip_leg.start_time":      "a date-time with a time of day, stored as given",
	"add_trip_leg.end_time":        "a date-time with a time of day, stored as given",
	"configure_provider.endpoint":  "a URL",
	"search_flights.depart_after":  "a time of day (HH:MM)",
	"search_flights.depart_before": "a time of day (HH:MM)",
	"search_route.depart_after":    "a time of day or a full date-time, not a calendar date",
}

func TestDateLikeToolPropertiesCarryTheMarker(t *testing.T) {
	s := NewServer()
	seen := map[string]bool{}
	var problems []string
	for name, def := range s.toolDefs {
		for prop, p := range def.InputSchema.Properties {
			if p.Type != "string" || !dateLikeProperty.MatchString(prop) {
				continue
			}
			key := name + "." + prop
			marked := strings.Contains(p.Description, "YYYY-MM-DD")
			if reason, listed := notADateProperty[key]; listed {
				seen[key] = true
				if reason == "" || marked {
					problems = append(problems, key+": allow-list entry without a reason, or its description has the date marker")
				}
				continue
			}
			if !marked {
				problems = append(problems, key+": name looks like a date, description lacks YYYY-MM-DD ("+p.Description+")")
			}
		}
	}
	for key := range notADateProperty {
		if !seen[key] {
			problems = append(problems, key+": stale allow-list entry")
		}
	}
	sort.Strings(problems)
	for _, p := range problems {
		t.Error(p)
	}
}
