package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Conformance of events/list and events/poll to the Events extension
// (io.modelcontextprotocol/events, SEP-3415):
// https://modelcontextprotocol.io/seps/3415-events-extension.md
//
// The request below is the poll request example from that page, with the event
// name and arguments of this server. Field names, types and the required
// fields of the results are the ones its tables and examples give. The
// extension is Beta: if it changes, this test is the place to see it.

const specPollRequest = `{
  "name": "price_drop",
  "arguments": {},
  "cursor": null,
  "maxAgeMs": 300000,
  "maxEvents": 50
}`

func specParams(t *testing.T, raw string) map[string]any {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	p["_meta"] = eventsMeta(true)
	return p
}

func isString(v any) bool { _, ok := v.(string); return ok }
func isBool(v any) bool   { _, ok := v.(bool); return ok }
func isNumber(v any) bool { _, ok := v.(float64); return ok }
func isObject(v any) bool { _, ok := v.(map[string]any); return ok }

func TestEventsListMatchesTheSpecShape(t *testing.T) {
	s, _, _ := eventsServer(t)
	resp := s.HandleRequest(jsonRequest(t, "events/list", 1, map[string]any{"_meta": eventsMeta(true)}))
	if resp.Error != nil {
		t.Fatal(resp.Error.Message)
	}
	res := resultMap(t, resp.Result)
	if res["resultType"] != "complete" {
		t.Fatalf("resultType = %v, want complete", res["resultType"])
	}
	events, _ := res["events"].([]any)
	if len(events) == 0 {
		t.Fatal("events is empty")
	}
	modes := map[string]bool{"poll": true, "push": true, "webhook": true}
	for _, e := range events {
		et, _ := e.(map[string]any)
		if !isString(et["name"]) || et["name"] == "" {
			t.Errorf("event type name: %v", et["name"])
		}
		if d, ok := et["description"]; ok && !isString(d) {
			t.Errorf("description must be a string: %v", d)
		}
		delivery, _ := et["delivery"].([]any)
		if len(delivery) == 0 {
			t.Errorf("delivery must be a non-empty subset of poll, push, webhook: %v", et["delivery"])
		}
		for _, m := range delivery {
			if s, _ := m.(string); !modes[s] {
				t.Errorf("unknown delivery mode %v", m)
			}
		}
		for _, k := range []string{"inputSchema", "payloadSchema"} {
			schema, ok := et[k].(map[string]any)
			if !ok || schema["type"] != "object" {
				t.Errorf("%s must be a JSON Schema object: %v", k, et[k])
			}
		}
	}
}

func TestEventsPollMatchesTheSpecShape(t *testing.T) {
	s, store, id := eventsServer(t)
	recordPrices(t, id, store, 200)
	start := pollResult(t, s, specParams(t, specPollRequest))
	recordPrices(t, id, store, 150)
	req := specParams(t, specPollRequest)
	req["cursor"] = start["cursor"]
	res := pollResult(t, s, req)

	if res["resultType"] != "complete" {
		t.Fatalf("resultType = %v, want complete", res["resultType"])
	}
	if !isString(res["cursor"]) && res["cursor"] != nil {
		t.Errorf("cursor must be a string or null: %v", res["cursor"])
	}
	if !isBool(res["truncated"]) || !isBool(res["hasMore"]) || !isNumber(res["nextPollMs"]) {
		t.Errorf("truncated, hasMore (booleans) and nextPollMs (number) are required: %v", res)
	}
	events, _ := res["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("events = %v, want one occurrence", events)
	}
	ev, _ := events[0].(map[string]any)
	if !isString(ev["eventId"]) || !isString(ev["name"]) || !isString(ev["timestamp"]) || !isObject(ev["data"]) {
		t.Errorf("an occurrence needs eventId, name, timestamp (strings) and data (object): %v", ev)
	}
	if _, err := time.Parse(time.RFC3339Nano, ev["timestamp"].(string)); err != nil {
		t.Errorf("timestamp is not ISO 8601: %v", err)
	}

	// data conforms to the payloadSchema this server published.
	list := s.HandleRequest(jsonRequest(t, "events/list", 2, map[string]any{"_meta": eventsMeta(true)}))
	et := resultMap(t, list.Result)["events"].([]any)[0].(map[string]any)
	props := mapField(t, et["payloadSchema"].(map[string]any), "properties")
	for k := range ev["data"].(map[string]any) {
		if _, declared := props[k]; !declared {
			t.Errorf("data field %q is not in payloadSchema", k)
		}
	}
}

// A poll that cannot start from the supplied cursor says so in the result body,
// never as a JSON-RPC error, and hands back a fresh cursor.
func TestEventsPollTruncatedIsAResultNotAnError(t *testing.T) {
	s, store, id := eventsServer(t)
	recordPrices(t, id, store, 200, 190)
	start := pollResult(t, s, specParams(t, specPollRequest))
	// The database the cursor was issued by is gone: the client may have missed
	// events, which the result says, with a fresh cursor.
	if err := os.Remove(filepath.Join(store.Dir(), "watch.db")); err != nil {
		t.Fatal(err)
	}
	req := specParams(t, specPollRequest)
	req["cursor"] = start["cursor"]
	res := pollResult(t, s, req)
	if res["truncated"] != true {
		t.Fatalf("truncated = %v, want true: %v", res["truncated"], res)
	}
	if c, _ := res["cursor"].(string); c == "" {
		t.Fatalf("a truncated result carries a fresh cursor: %v", res)
	}
}
