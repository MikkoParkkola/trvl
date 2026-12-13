package mcp

import (
	"testing"
)

func recordPrices(t *testing.T, id string, store interface {
	RecordPrice(string, float64, string) error
}, prices ...float64) {
	t.Helper()
	for _, p := range prices {
		if err := store.RecordPrice(id, p, "EUR"); err != nil {
			t.Fatal(err)
		}
	}
}

func pollResult(t *testing.T, s *Server, params map[string]any) map[string]any {
	t.Helper()
	resp := s.HandleRequest(jsonRequest(t, "events/poll", 1, params))
	if resp.Error != nil {
		t.Fatalf("events/poll: %d %s", resp.Error.Code, resp.Error.Message)
	}
	return resultMap(t, resp.Result)
}

func TestEventsPollDeliversARecordedDropAfterTheCursor(t *testing.T) {
	s, store, id := eventsServer(t)
	recordPrices(t, id, store, 200)

	first := pollResult(t, s, pollParams(true, nil))
	if evs, _ := first["events"].([]any); len(evs) != 0 {
		t.Fatalf("a null cursor delivers nothing: %v", evs)
	}
	cursor, _ := first["cursor"].(string)
	if cursor == "" {
		t.Fatalf("no cursor returned: %v", first)
	}
	if ms, _ := first["nextPollMs"].(float64); ms < 60000 {
		t.Fatalf("nextPollMs = %v, want the checker cadence", first["nextPollMs"])
	}

	recordPrices(t, id, store, 150)
	got := pollResult(t, s, pollParams(true, map[string]any{"cursor": cursor}))
	evs, _ := got["events"].([]any)
	if len(evs) != 1 {
		t.Fatalf("events = %v, want one drop", evs)
	}
	ev, _ := evs[0].(map[string]any)
	if ev["name"] != "price_drop" || ev["eventId"] == "" || ev["timestamp"] == nil {
		t.Fatalf("occurrence = %v", ev)
	}
	// In poll delivery the cursor travels on the result, not on each occurrence.
	if _, has := ev["cursor"]; has {
		t.Fatalf("a poll occurrence carries no cursor: %v", ev)
	}
	if got["hasMore"] != false || got["truncated"] != false {
		t.Fatalf("hasMore and truncated are always present booleans: %v", got)
	}
	data := mapField(t, ev, "data")
	if data["watch_id"] != id || data["previous_price"] != float64(200) || data["price"] != float64(150) || data["currency"] != "EUR" {
		t.Fatalf("data = %v", data)
	}
	if data["below_goal"] != false {
		t.Fatalf("150 is not under the goal of 100: %v", data)
	}
	if _, leaks := data["webhook_url"]; leaks {
		t.Fatalf("payload leaks the watch's webhook url: %v", data)
	}
}

func TestEventsPollRejectsBadInputWithOneShape(t *testing.T) {
	s, _, _ := eventsServer(t)
	for name, params := range map[string]map[string]any{
		"malformed cursor":       pollParams(true, map[string]any{"cursor": "not-a-cursor"}),
		"empty cursor string":    pollParams(true, map[string]any{"cursor": ""}),
		"unknown watch":          pollParams(true, map[string]any{"arguments": map[string]any{"watch_id": "w-missing"}}),
		"empty watch id":         pollParams(true, map[string]any{"arguments": map[string]any{"watch_id": ""}}),
		"non-string watch id":    pollParams(true, map[string]any{"arguments": map[string]any{"watch_id": 7}}),
		"negative maxAgeMs":      pollParams(true, map[string]any{"maxAgeMs": -1}),
		"overflowing maxAgeMs":   pollParams(true, map[string]any{"maxAgeMs": 9.0e18}),
		"non-positive maxEvents": pollParams(true, map[string]any{"maxEvents": 0}),
	} {
		resp := s.HandleRequest(jsonRequest(t, "events/poll", 1, params))
		if resp.Error == nil || resp.Error.Code != -32602 {
			t.Errorf("%s: response = %+v, want invalid params (-32602)", name, resp)
		}
	}
}

// SEP-3415: an unknown event name is NotFound (-32023) with data.kind "event".
func TestEventsPollUnknownEventNameIsNotFound(t *testing.T) {
	s, _, _ := eventsServer(t)
	resp := s.HandleRequest(jsonRequest(t, "events/poll", 1, pollParams(true, map[string]any{"name": "nope"})))
	if resp.Error == nil || resp.Error.Code != -32023 {
		t.Fatalf("response = %+v, want NotFound (-32023)", resp)
	}
	data, _ := resp.Error.Data.(map[string]any)
	if data["kind"] != "event" {
		t.Fatalf("error data = %v, want kind event", resp.Error.Data)
	}
}

// SEP-3415: over HTTP, events/poll carries Mcp-Name equal to params.name.
func TestEventsPollNeedsTheMcpNameHeader(t *testing.T) {
	req := jsonRequest(t, "events/poll", 1, pollParams(true, nil))
	if err := headerContractError(protocolVersion20260728, "events/poll", "price_drop", req); err != nil {
		t.Fatalf("matching Mcp-Name refused: %v", err.Message)
	}
	if err := headerContractError(protocolVersion20260728, "events/poll", "", req); err == nil || err.Code != codeHeaderMismatch {
		t.Fatalf("missing Mcp-Name: %+v, want HeaderMismatch", err)
	}
	if err := headerContractError(protocolVersion20260728, "events/poll", "other", req); err == nil || err.Code != codeHeaderMismatch {
		t.Fatalf("wrong Mcp-Name: %+v, want HeaderMismatch", err)
	}
	list := jsonRequest(t, "events/list", 2, map[string]any{"_meta": eventsMeta(true)})
	if err := headerContractError(protocolVersion20260728, "events/list", "", list); err != nil {
		t.Fatalf("events/list carries no Mcp-Name: %v", err.Message)
	}
}

func TestEventsPollMaxEventsCapsThePageAndSetsHasMore(t *testing.T) {
	s, store, id := eventsServer(t)
	recordPrices(t, id, store, 1000)
	start := pollResult(t, s, pollParams(true, nil))
	cursor, _ := start["cursor"].(string)
	for p := 990.0; p > 960; p -= 10 { // three drops
		recordPrices(t, id, store, p)
	}
	page := pollResult(t, s, pollParams(true, map[string]any{"cursor": cursor, "maxEvents": 2}))
	if evs, _ := page["events"].([]any); len(evs) != 2 || page["hasMore"] != true {
		t.Fatalf("page = %v, want 2 events and hasMore", page)
	}
	rest := pollResult(t, s, pollParams(true, map[string]any{"cursor": page["cursor"], "maxEvents": 2}))
	if evs, _ := rest["events"].([]any); len(evs) != 1 || rest["hasMore"] != false {
		t.Fatalf("rest = %v, want the last event and no hasMore", rest)
	}
}

func TestEventsPollShortensTheIntervalWhileMoreAreQueued(t *testing.T) {
	s, store, id := eventsServer(t)
	recordPrices(t, id, store, 1000)
	start := pollResult(t, s, pollParams(true, nil))
	cursor, _ := start["cursor"].(string)
	for p := 990.0; p > 700; p -= 10 { // 30 drops
		recordPrices(t, id, store, p)
	}
	prevLimit := eventsPageLimit
	eventsPageLimit = 10
	t.Cleanup(func() { eventsPageLimit = prevLimit })
	page := pollResult(t, s, pollParams(true, map[string]any{"cursor": cursor}))
	if evs, _ := page["events"].([]any); len(evs) != 10 {
		t.Fatalf("page = %d events, want 10", len(evs))
	}
	if ms, _ := page["nextPollMs"].(float64); ms > 5000 {
		t.Fatalf("nextPollMs = %v, want a short interval while more remain", page["nextPollMs"])
	}
}
