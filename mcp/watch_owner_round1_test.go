package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/watch"
)

// MIK-11359 round 1.

// A sub, a username and a client_id with the same value are three different
// subjects: the owner names the claim it came from.
func TestHTTPSameValueInDifferentClaimsIsADifferentOwner(t *testing.T) {
	hs := httpWatchHandler(t)
	for _, token := range []string{"tok-sub-x", "tok-client-x"} {
		if _, status := postHTTPToolCall(t, hs, token, "watch_price", watchPriceArgs("BCN")); status != http.StatusOK {
			t.Fatalf("%s: status %d", token, status)
		}
	}
	for _, token := range []string{"tok-sub-x", "tok-client-x"} {
		resp, _ := postHTTPToolCall(t, hs, token, "list_watches", nil)
		if ids := listedIDsFromStructured(httpStructured(t, resp)); len(ids) != 1 {
			t.Fatalf("%s sees %v, want only its own watch", token, ids)
		}
	}
}

// A token that names nobody (no sub, username or client_id) cannot own watches:
// it is refused before any request reaches a handler.
func TestHTTPOAuthTokenWithoutASubjectIsRefused(t *testing.T) {
	hs := httpWatchHandler(t)
	_, status := postHTTPToolCall(t, hs, "tok-nosub", "list_watches", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 for a token with no subject", status)
	}
}

// The subject is what the token earned, never what the body says.
func TestHTTPForgedSubjectInTheBodyIsIgnored(t *testing.T) {
	hs := httpWatchHandler(t)
	if _, status := postHTTPToolCall(t, hs, "tok-bob", "watch_price", watchPriceArgs("AMS")); status != http.StatusOK {
		t.Fatalf("bob watch_price: status %d", status)
	}
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","subject":"oauth:bob","owner":"oauth:bob","params":{"name":"list_watches","arguments":{},"subject":"oauth:bob"}}`
	rr := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/mcp", bytes.NewReader([]byte(body)))
	r.Header.Set("Authorization", "Bearer tok-alice")
	hs.handleMCP(rr, r)
	var resp Response
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response %q: %v", rr.Body.String(), err)
	}
	if ids := listedIDsFromStructured(httpStructured(t, resp)); len(ids) != 0 {
		t.Fatalf("alice posting bob's subject sees %v, want nothing", ids)
	}
}

func listedIDsFromStructured(structured map[string]any) []string {
	list, _ := structured["watches"].([]any)
	var ids []string
	for _, w := range list {
		m, _ := w.(map[string]any)
		ids = append(ids, asString(m["id"]))
	}
	return ids
}

// Flight searches, the trip summary and the price cache are session state: they
// belong to the caller that ran the search.
func TestTripStateIsPartitionedByOwner(t *testing.T) {
	emptyWatchHome(t)
	s := NewServer()
	s.recordSearchFor(subjectAlice, "flight", "HEL->BCN 2027-03-01", 99, "EUR")

	hasWatchURI := func(owner string) bool {
		for _, r := range s.listResourcesFor(owner) {
			if strings.HasPrefix(r.URI, "trvl://watch/HEL-BCN") {
				return true
			}
		}
		return false
	}
	if !hasWatchURI(subjectAlice) {
		t.Fatal("alice does not see her own search resource")
	}
	if hasWatchURI(subjectBob) || hasWatchURI("") {
		t.Fatal("another caller sees alice's flight search in the resource list")
	}
	summary, err := s.readTripSummaryFor(subjectBob)
	if err != nil {
		t.Fatal(err)
	}
	if text := summary.Contents[0].Text; strings.Contains(text, "BCN") {
		t.Fatalf("bob's trip summary shows alice's search: %s", text)
	}
	if watchCacheKey(subjectAlice, "HEL", "BCN", "2027-03-01", "EUR") == watchCacheKey(subjectBob, "HEL", "BCN", "2027-03-01", "EUR") {
		t.Fatal("the price cache key is shared between callers")
	}
}

// Observations feed the nudge engine; only the caller's own may reach it.
func TestNudgeHistoryIsLimitedToTheCallersWatches(t *testing.T) {
	mine := []watch.Watch{{ID: "w-mine"}}
	history := []watch.PricePoint{
		{WatchID: "w-mine", Price: 100},
		{WatchID: "w-theirs", Price: 90},
		{RouteKey: "FLIGHT|HEL|BCN|2027-03-01", Price: 80},
	}
	got := historyOfWatches(history, mine)
	if len(got) != 1 || got[0].WatchID != "w-mine" {
		t.Fatalf("history = %+v, want only the caller's watch points", got)
	}
}

// Resources read a current store, not the one opened at start-up.
func TestWatchResourcesSeeWatchesCreatedAfterStart(t *testing.T) {
	emptyWatchHome(t)
	s := NewServer()
	made := callAs(t, s, subjectAlice, "watch_price", watchPriceArgs("BCN"))
	id := asString(made.structured["watch_id"])
	found := false
	for _, r := range s.listResourcesFor(subjectAlice) {
		if r.URI == "trvl://watch/"+id {
			found = true
		}
	}
	if !found {
		t.Fatalf("watch %s created after start-up is missing from alice's resources", id)
	}
	if _, err := s.readResourceFor(subjectAlice, "trvl://watch/"+id); err != nil {
		t.Fatalf("reading it: %v", err)
	}
}
