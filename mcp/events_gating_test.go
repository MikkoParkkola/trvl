package mcp

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/watch"
)

// MIK-11113: price drops are served as io.modelcontextprotocol/events with poll
// delivery. The store is the user's own watch store ($HOME/.trvl), shared with
// whatever process runs the watch checker.

const eventsExtension = "io.modelcontextprotocol/events"

func eventsMeta(optIn bool) map[string]any {
	meta := map[string]any{metaProtocolVersion: protocolVersion20260728}
	if optIn {
		meta["io.modelcontextprotocol/clientCapabilities"] = map[string]any{
			"extensions": map[string]any{eventsExtension: map[string]any{}},
		}
	}
	return meta
}

// eventsServer returns a server whose watch store lives in a temp HOME, the
// store a watch checker would write to, and the id of one watch in it.
func eventsServer(t *testing.T) (*Server, *watch.Store, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	store, err := watch.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	id, _, err := store.Add(watch.Watch{Type: "flight", Origin: "HEL", Destination: "BCN", BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(), store, id
}

func pollParams(optIn bool, args map[string]any) map[string]any {
	p := map[string]any{"_meta": eventsMeta(optIn), "name": "price_drop", "arguments": map[string]any{}, "cursor": nil}
	for k, v := range args {
		p[k] = v
	}
	return p
}

func TestDiscoverAdvertisesEventsOnlyFor2026(t *testing.T) {
	s := NewServer()
	disc := jsonRequest(t, "server/discover", 1, map[string]any{"_meta": eventsMeta(false)})
	resp := s.HandleRequest(disc)
	if resp.Error != nil {
		t.Fatal(resp.Error.Message)
	}
	caps := mapField(t, resultMap(t, resp.Result), "capabilities")
	ext := mapField(t, caps, "extensions")
	if _, ok := ext[eventsExtension]; !ok {
		t.Fatalf("server/discover extensions = %v, want %s", ext, eventsExtension)
	}

	// The legacy initialize handshake is left as it was.
	handshake := jsonRequest(t, "initialize", 2, map[string]any{
		"protocolVersion": protocolVersion20251125,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "t", "version": "1"},
	})
	init := s.HandleRequest(handshake)
	if init.Error != nil {
		t.Fatal(init.Error.Message)
	}
	if got := mapField(t, resultMap(t, init.Result), "capabilities"); got["extensions"] != nil {
		t.Fatalf("initialize capabilities carry extensions: %v", got["extensions"])
	}
}

func TestEventsListDescribesPriceDropWithPollOnly(t *testing.T) {
	s, _, _ := eventsServer(t)
	resp := s.HandleRequest(jsonRequest(t, "events/list", 1, map[string]any{"_meta": eventsMeta(true)}))
	if resp.Error != nil {
		t.Fatal(resp.Error.Message)
	}
	list, _ := resultMap(t, resp.Result)["events"].([]any)
	if len(list) != 1 {
		t.Fatalf("events = %v, want one event type", list)
	}
	et, _ := list[0].(map[string]any)
	if et["name"] != "price_drop" {
		t.Fatalf("name = %v", et["name"])
	}
	if d := stringList(t, et["delivery"]); len(d) != 1 || d[0] != "poll" {
		t.Fatalf("delivery = %v, want [poll]", d)
	}
	for _, k := range []string{"inputSchema", "payloadSchema"} {
		if _, ok := et[k].(map[string]any); !ok {
			t.Fatalf("%s missing: %v", k, et)
		}
	}
}

func TestEventsAreRefusedUnlessBothSidesOptIn(t *testing.T) {
	s, _, _ := eventsServer(t)
	for name, req := range map[string]*Request{
		"list without client opt-in": jsonRequest(t, "events/list", 1, map[string]any{"_meta": eventsMeta(false)}),
		"list on a 2025 request":     jsonRequest(t, "events/list", 2, map[string]any{}),
		"poll without client opt-in": jsonRequest(t, "events/poll", 3, pollParams(false, nil)),
		"poll on a 2025 request":     jsonRequest(t, "events/poll", 4, map[string]any{"name": "price_drop", "cursor": nil}),
	} {
		resp := s.HandleRequest(req)
		if resp.Error == nil || resp.Error.Code != -32601 {
			t.Errorf("%s: response = %+v, want method not found (-32601)", name, resp)
		}
	}
}
