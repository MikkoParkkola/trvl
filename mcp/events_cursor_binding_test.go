package mcp

import "testing"

// MIK-11113: a cursor belongs to the watch filter it was issued for.
func TestEventsPollCursorIsBoundToItsWatchFilter(t *testing.T) {
	s, _, id := eventsServer(t)
	forWatch := pollResult(t, s, pollParams(true, map[string]any{"arguments": map[string]any{"watch_id": id}}))
	cursor, _ := forWatch["cursor"].(string)
	if cursor == "" {
		t.Fatalf("no cursor: %v", forWatch)
	}
	// The same filter resumes.
	pollResult(t, s, pollParams(true, map[string]any{"arguments": map[string]any{"watch_id": id}, "cursor": cursor}))
	// Without the filter, the cursor is not valid.
	resp := s.HandleRequest(jsonRequest(t, "events/poll", 1, pollParams(true, map[string]any{"cursor": cursor})))
	if resp.Error == nil || resp.Error.Code != -32602 {
		t.Fatalf("response = %+v, want invalid params (-32602) for a cursor used with another filter", resp)
	}
}
