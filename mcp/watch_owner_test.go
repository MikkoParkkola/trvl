package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

// MIK-11359: over HTTP an OAuth caller sees and acts on only its own watches.
// The subject rides on the request (set by the HTTP layer after it
// authenticates); the empty subject is the local one.

const (
	subjectAlice = "oauth:alice"
	subjectBob   = "oauth:bob"
)

type asCall struct {
	text       string
	structured map[string]any
	isError    bool
}

// callAs makes a tools/call as the given subject.
func callAs(t *testing.T, s *Server, subject, tool string, args map[string]any) asCall {
	t.Helper()
	req := jsonRequest(t, "tools/call", 1, map[string]any{"name": tool, "arguments": args})
	req.subject = subject
	resp := s.HandleRequest(req)
	if resp == nil {
		t.Fatal("nil response")
	}
	raw, err := json.Marshal(resp.Result)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Content           []ContentBlock `json:"content"`
		StructuredContent map[string]any `json:"structuredContent"`
		IsError           bool           `json:"isError"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		b.WriteString(c.Text)
	}
	return asCall{text: b.String(), structured: res.StructuredContent, isError: res.IsError}
}

func watchPriceArgs(dest string) map[string]any {
	return map[string]any{"type": "flight", "origin": "HEL", "destination": dest, "date": "2027-03-01", "target_price": 100.0, "currency": "EUR"}
}

func listedIDs(t *testing.T, c asCall) []string {
	t.Helper()
	list, _ := c.structured["watches"].([]any)
	var ids []string
	for _, w := range list {
		m, _ := w.(map[string]any)
		ids = append(ids, asString(m["id"]))
	}
	return ids
}

func emptyWatchHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
}

func TestTwoSubjectsNeverSeeEachOthersWatches(t *testing.T) {
	emptyWatchHome(t)
	s := NewServer()

	a := callAs(t, s, subjectAlice, "watch_price", watchPriceArgs("BCN"))
	b := callAs(t, s, subjectBob, "watch_price", watchPriceArgs("BCN")) // the same route
	local := callAs(t, s, "", "watch_price", watchPriceArgs("AMS"))
	for name, c := range map[string]asCall{"alice": a, "bob": b, "local": local} {
		if c.isError {
			t.Fatalf("%s: watch_price failed: %s", name, c.text)
		}
	}
	idA, idB := asString(a.structured["watch_id"]), asString(b.structured["watch_id"])
	if idA == "" || idA == idB {
		t.Fatalf("alice %q and bob %q must hold separate watches for the same route", idA, idB)
	}

	for who, want := range map[string]string{subjectAlice: idA, subjectBob: idB, "": asString(local.structured["watch_id"])} {
		got := listedIDs(t, callAs(t, s, who, "list_watches", nil))
		if len(got) != 1 || got[0] != want {
			t.Errorf("list_watches as %q = %v, want only %s", who, got, want)
		}
	}
}
