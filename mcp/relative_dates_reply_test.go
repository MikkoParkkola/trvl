package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func fixedClock() time.Time { return time.Date(2026, 12, 12, 18, 30, 0, 0, time.UTC) }

// clockProbeServer has a fixed clock and one extra tool with a single date input.
func clockProbeServer() *Server {
	s := NewServer()
	s.clock = fixedClock
	s.toolDefs["zz_clock_probe"] = ToolDef{
		Name: "zz_clock_probe",
		InputSchema: InputSchema{Type: "object", Properties: map[string]Property{
			"stay_date": {Type: "string", Description: "Day of the stay (YYYY-MM-DD)"},
		}},
	}
	s.handlers["zz_clock_probe"] = func(context.Context, map[string]any, ElicitFunc, SamplingFunc, ProgressFunc) ([]ContentBlock, interface{}, error) {
		return []ContentBlock{{Type: "text", Text: "done"}}, map[string]any{"fine": 1}, nil
	}
	return s
}

// callText runs tools/call and returns every text block of the reply.
func callText(t *testing.T, s *Server, name string, args map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"name": name, "arguments": args})
	if err != nil {
		t.Fatal(err)
	}
	resp := s.handleToolsCall(&Request{JSONRPC: "2.0", ID: 7, Method: "tools/call", Params: raw})
	if resp.Error != nil {
		t.Fatalf("%s failed: %v", name, resp.Error.Message)
	}
	res, isResult := resp.Result.(ToolCallResult)
	if !isResult {
		t.Fatalf("%s: unexpected result type %T", name, resp.Result)
	}
	var texts []string
	for _, block := range res.Content {
		texts = append(texts, block.Text)
	}
	return strings.Join(texts, "\n")
}

// A reply to a call that used today or tomorrow names the ISO date it became and
// the zone it was resolved in, direct or through the router.
func TestReplyStatesTheResolvedDate(t *testing.T) {
	s := clockProbeServer()
	replies := map[string]string{
		"direct": callText(t, s, "zz_clock_probe", map[string]any{"stay_date": "tomorrow"}),
		"router": callText(t, s, "travel", map[string]any{
			"intent": "zz_clock_probe",
			"params": map[string]any{"stay_date": "tomorrow"},
		}),
	}
	for label, text := range replies {
		for _, want := range []string{"stay_date", "tomorrow", "2026-12-13", "time zone"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: reply lacks %q:\n%s", label, want, text)
			}
		}
	}

	// An ISO date was not resolved, so the reply says nothing about resolution.
	iso := callText(t, s, "zz_clock_probe", map[string]any{"stay_date": "2026-12-20"})
	if strings.Contains(iso, "time zone") {
		t.Errorf("a reply to an ISO date mentions resolution:\n%s", iso)
	}
}

// A call that fails after resolving a relative date still says what the word
// became, so the caller can see which day was tried.
func TestErrorReplyStatesTheResolvedDate(t *testing.T) {
	s := clockProbeServer()
	s.handlers["zz_clock_probe"] = func(context.Context, map[string]any, ElicitFunc, SamplingFunc, ProgressFunc) ([]ContentBlock, interface{}, error) {
		return nil, nil, errors.New("provider unavailable")
	}
	raw, _ := json.Marshal(map[string]any{"name": "zz_clock_probe", "arguments": map[string]any{"stay_date": "tomorrow"}})
	resp := s.handleToolsCall(&Request{JSONRPC: "2.0", ID: 9, Method: "tools/call", Params: raw})
	res, ok := resp.Result.(ToolCallResult)
	if !ok || !res.IsError {
		t.Fatalf("expected an error result, got %#v", resp.Result)
	}
	var texts []string
	for _, block := range res.Content {
		texts = append(texts, block.Text)
	}
	all := strings.Join(texts, "\n")
	for _, want := range []string{"provider unavailable", "stay_date", "2026-12-13"} {
		if !strings.Contains(all, want) {
			t.Errorf("error reply lacks %q:\n%s", want, all)
		}
	}
}

// Validation reads the clock the call was resolved with, not the wall clock.
func TestValidateDateUsesTheInvocationClock(t *testing.T) {
	ctx := withInvocationNow(context.Background(), time.Date(2030, 6, 15, 12, 0, 0, 0, time.UTC))
	if _, err := validateDateCtx(ctx, map[string]any{"d": "2030-06-14"}, "d"); err == nil {
		t.Error("a date past at the invocation clock was accepted")
	}
	if got, err := validateDateCtx(ctx, map[string]any{"d": "2030-06-15"}, "d"); err != nil || got != "2030-06-15" {
		t.Errorf("the invocation clock's own day: %q, %v", got, err)
	}
	if err := validateDateRangeCtx(ctx, "2030-06-15", "2030-06-14"); err == nil {
		t.Error("an end before the start was accepted")
	}
}
