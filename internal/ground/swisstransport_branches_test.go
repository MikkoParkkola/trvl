package ground

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A Swiss origin with a foreign destination sends the destination by name; a
// non-200 reply and an unreadable body are errors, never an empty answer.
func TestSearchSwissTransportErrorsAndForeignDestination(t *testing.T) {
	var reply func(w http.ResponseWriter)
	toSeen := make(chan string, 1)
	withSwissTransportServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case toSeen <- r.URL.Query().Get("to"):
		default:
		}
		reply(w)
	}))
	ctx := context.Background()

	reply = func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{"connections":[]}`)) }
	if _, err := SearchSwissTransport(ctx, "Zurich", "Milano Centrale", "2026-12-17"); err != nil {
		t.Fatalf("Zurich→Milano: %v", err)
	}
	if to := <-toSeen; to != "Milano Centrale" {
		t.Errorf("to = %q; a foreign destination must reach the API by name", to)
	}

	reply = func(w http.ResponseWriter) { http.Error(w, "busy", http.StatusServiceUnavailable) }
	if _, err := SearchSwissTransport(ctx, "Zurich", "Bern", "2026-12-17"); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Errorf("503 reply: err = %v, want an HTTP 503 error", err)
	}
	<-toSeen

	reply = func(w http.ResponseWriter) { _, _ = w.Write([]byte(`{not json`)) }
	if _, err := SearchSwissTransport(ctx, "Zurich", "Bern", "2026-12-17"); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Errorf("bad body: err = %v, want a decode error", err)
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
	cases := map[string][]models.GroundLeg{
		"bus":   {{Type: "bus"}, {Type: "walk"}},
		"mixed": {{Type: "tram"}, {Type: "ferry"}},
		"":      {{Type: "walk"}},
	}
	for want, legs := range cases {
		if got := swissTransportRouteType(legs); got != want {
			t.Errorf("legs %v: type = %q, want %q", legs, got, want)
		}
	}
}
