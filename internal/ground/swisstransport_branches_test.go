package ground

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// fixedSwissServer answers every request with reply and records the "to"
// query of the last request; requests reports how many arrived.
func fixedSwissServer(t *testing.T, reply func(w http.ResponseWriter)) (lastTo func() string, requests func() int) {
	t.Helper()
	got := make(chan string, 8)
	withSwissTransportServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case got <- r.URL.Query().Get("to"):
		default:
			t.Error("more requests than expected")
		}
		reply(w)
	}))
	var seen []string
	drain := func() {
		for {
			select {
			case to := <-got:
				seen = append(seen, to)
			default:
				return
			}
		}
	}
	lastTo = func() string {
		drain()
		if len(seen) == 0 {
			return ""
		}
		return seen[len(seen)-1]
	}
	requests = func() int { drain(); return len(seen) }
	return lastTo, requests
}

// A Swiss origin with a foreign destination sends the destination by name.
func TestSearchSwissTransportForeignDestinationByName(t *testing.T) {
	lastTo, requests := fixedSwissServer(t, func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"connections":[]}`)) })
	if _, err := SearchSwissTransport(context.Background(), "Zurich", "Milano Centrale", "2026-12-17"); err != nil {
		t.Fatalf("Zurich→Milano: %v", err)
	}
	if n := requests(); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
	if to := lastTo(); to != "Milano Centrale" {
		t.Errorf("to = %q; a foreign destination must reach the API by name", to)
	}
}

// A non-200 reply and an unreadable body are errors, never an empty answer.
func TestSearchSwissTransportReplyErrors(t *testing.T) {
	cases := []struct {
		name, want string
		reply      func(w http.ResponseWriter)
	}{
		{"503", "HTTP 503", func(w http.ResponseWriter) { http.Error(w, "busy", http.StatusServiceUnavailable) }},
		{"bad body", "decode", func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{not json`)) }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, requests := fixedSwissServer(t, c.reply)
			_, err := SearchSwissTransport(context.Background(), "Zurich", "Bern", "2026-12-17")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want one containing %q", err, c.want)
			}
			if n := requests(); n != 1 {
				t.Errorf("requests = %d, want 1", n)
			}
		})
	}
}

func TestLookupSwissStationName(t *testing.T) {
	withSwissTransportServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("id") {
		case "8503000":
			_, _ = w.Write([]byte(`{"station":{"id":"8503000","name":"Zürich HB"}}`))
		default:
			_, _ = w.Write([]byte(`{"station":{"id":"","name":""}}`))
		}
	}))
	ctx := context.Background()
	if name, err := lookupSwissStationName(ctx, "8503000"); err != nil || name != "Zürich HB" {
		t.Errorf("8503000 = %q, %v; want Zürich HB", name, err)
	}
	if _, err := lookupSwissStationName(ctx, "8599999"); err == nil {
		t.Error("unknown id resolved; want an error so the live table test catches drift")
	}
}

func TestSwissTransportDurationFallsBackToTimes(t *testing.T) {
	if got := swissTransportDuration("00d02:51:00", "", ""); got != 171 {
		t.Errorf("API duration = %d, want 171", got)
	}
	if got := swissTransportDuration("", "2026-12-17T08:00:00+01:00", "2026-12-17T09:30:00+01:00"); got != 90 {
		t.Errorf("fallback duration = %d, want 90", got)
	}
}

func TestSwissTransportRouteTypeNonRail(t *testing.T) {
	cases := []struct {
		want string
		legs []models.GroundLeg
	}{
		{"bus", []models.GroundLeg{{Type: "bus"}, {Type: "walk"}}},
		{"mixed", []models.GroundLeg{{Type: "tram"}, {Type: "ferry"}}},
		{"", []models.GroundLeg{{Type: "walk"}}},
	}
	for _, c := range cases {
		if got := swissTransportRouteType(c.legs); got != c.want {
			t.Errorf("legs %v: type = %q, want %q", c.legs, got, c.want)
		}
	}
}
