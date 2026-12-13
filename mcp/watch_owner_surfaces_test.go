package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/watch"
)

// MIK-11359: the other MCP surfaces that read watches follow the same partition.

func ownedWatches(t *testing.T) (alice, bob string, store *watch.Store) {
	t.Helper()
	_, store, local := eventsServer(t) // temp HOME; the helper also stores one local watch
	_ = local
	var err error
	alice, _, err = store.Add(watch.Watch{Owner: subjectAlice, Type: "flight", Origin: "HEL", Destination: "BCN", BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	bob, _, err = store.Add(watch.Watch{Owner: subjectBob, Type: "flight", Origin: "HEL", Destination: "AMS", BelowPrice: 100, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	return alice, bob, store
}

func requestAs(t *testing.T, s *Server, subject, method string, params map[string]any) *Response {
	t.Helper()
	req := jsonRequest(t, method, 1, params)
	req.subject = subject
	return s.HandleRequest(req)
}

func TestWatchResourcesArePartitioned(t *testing.T) {
	alice, bob, _ := ownedWatches(t)
	s := NewServer()

	list := requestAs(t, s, subjectAlice, "resources/list", map[string]any{})
	if list.Error != nil {
		t.Fatal(list.Error.Message)
	}
	listText := fmtJSON(t, list.Result)
	if !strings.Contains(listText, "trvl://watch/"+alice) || strings.Contains(listText, "trvl://watch/"+bob) {
		t.Fatalf("alice's resources/list holds the wrong watches: %s", listText)
	}

	own := requestAs(t, s, subjectAlice, "resources/read", map[string]any{"uri": "trvl://watch/" + alice})
	if own.Error != nil {
		t.Fatalf("alice cannot read her own watch: %s", own.Error.Message)
	}
	other := requestAs(t, s, subjectAlice, "resources/read", map[string]any{"uri": "trvl://watch/" + bob})
	if other.Error == nil {
		t.Fatal("alice read bob's watch resource")
	}

	all := requestAs(t, s, subjectAlice, "resources/read", map[string]any{"uri": "trvl://watches"})
	allText := fmtJSON(t, all.Result)
	if strings.Contains(allText, "AMS") || !strings.Contains(allText, "BCN") {
		t.Fatalf("alice's trvl://watches shows another subject's route: %s", allText)
	}
}

func TestPriceDropEventsArePartitioned(t *testing.T) {
	alice, bob, store := ownedWatches(t)
	s := NewServer()
	poll := func(subject string, args map[string]any, cursor any) *Response {
		p := pollParams(true, map[string]any{"arguments": args, "cursor": cursor})
		return requestAs(t, s, subject, "events/poll", p)
	}
	start := poll(subjectAlice, map[string]any{}, nil)
	if start.Error != nil {
		t.Fatal(start.Error.Message)
	}
	cursor := resultMap(t, start.Result)["cursor"]
	recordPrices(t, alice, store, 300, 250)
	recordPrices(t, bob, store, 500, 450)

	page := poll(subjectAlice, map[string]any{}, cursor)
	events, _ := resultMap(t, page.Result)["events"].([]any)
	if len(events) != 1 || mapField(t, events[0].(map[string]any), "data")["watch_id"] != alice {
		t.Fatalf("alice's poll = %v, want only her drop", events)
	}
	if r := poll(subjectAlice, map[string]any{"watch_id": bob}, nil); r.Error == nil || r.Error.Code != -32602 {
		t.Fatalf("alice polling bob's watch id: %+v, want invalid params", r)
	}
	if r := poll(subjectBob, map[string]any{}, cursor); r.Error == nil || r.Error.Code != -32602 {
		t.Fatalf("bob using alice's cursor: %+v, want invalid params", r)
	}
}

// check_watches re-prices a caller's own watches, not everyone's.
func TestCheckWatchesChecksOnlyTheCallersWatches(t *testing.T) {
	alice, bob, _ := ownedWatches(t)
	var checked []string
	prev := checkWatchesChecker
	checkWatchesChecker = priceCheckerFunc(func(w watch.Watch) { checked = append(checked, w.ID) })
	t.Cleanup(func() { checkWatchesChecker = prev })

	callAs(t, NewServer(), subjectAlice, "check_watches", nil)
	if len(checked) != 1 || checked[0] != alice {
		t.Fatalf("alice's check_watches priced %v, want only %s (not %s)", checked, alice, bob)
	}
}

// Watches created through the other tools are owned by their creator too.
func TestOpportunityWatchesAreOwned(t *testing.T) {
	_, _, _ = eventsServer(t)
	s := NewServer()
	args := map[string]any{"favourites": []any{"BCN"}, "min_score": 70.0}
	a := callAs(t, s, subjectAlice, "watch_opportunities", args)
	b := callAs(t, s, subjectBob, "watch_opportunities", args)
	if a.isError || b.isError {
		t.Fatalf("watch_opportunities failed: %s / %s", a.text, b.text)
	}
	if asString(a.structured["watch_id"]) == asString(b.structured["watch_id"]) {
		t.Fatal("alice and bob share an opportunity watch")
	}
	listA := callAs(t, s, subjectAlice, "list_opportunity_watches", nil)
	if n := len(listedIDs(t, listA)); n != 1 {
		t.Fatalf("alice sees %d opportunity watches, want her own 1: %s", n, listA.text)
	}
	if got := listedIDs(t, listA); got[0] != asString(a.structured["watch_id"]) {
		t.Fatalf("alice lists %v, want %s", got, a.structured["watch_id"])
	}
}

// priceCheckerFunc adapts a function that records which watch was priced.
type priceCheckerFunc func(w watch.Watch)

func (f priceCheckerFunc) CheckPrice(_ context.Context, w watch.Watch) (float64, string, string, error) {
	f(w)
	return 0, "", "", nil
}

func fmtJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
