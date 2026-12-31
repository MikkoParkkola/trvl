package models

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// MIK-7989: a provider that blocks trvl from a cloud IP must be reported as
// blocked, not as "no results" and not lumped with rate limits or outages.
func TestClassifyProviderReason(t *testing.T) {
	cases := []struct{ msg, want string }{
		{"", ""},
		{"sncf: HTTP 403 Forbidden", ReasonBlocked},
		{"trainline: blocked by datadome challenge", ReasonBlocked},
		{"rome2rio: status 403", ReasonBlocked},
		{"kiwi: HTTP 429 Too Many Requests", ReasonRateLimited},
		{"google: rate limit exceeded (403 text in body)", ReasonRateLimited},
		{"wizzair: HTTP 503 Service Unavailable", ReasonUnavailable},
		{"easyjet: 502 Bad Gateway", ReasonUnavailable},
		{`italo: Get "https://italotreno.com/x": dial tcp: lookup italotreno.com: no such host`, ReasonDNS},
		{"lookup api.example.com on 10.0.0.1:53: server misbehaving", ReasonDNS},
		{"net/http: TLS handshake timeout", ReasonTimeout},
		{"read tcp 10.0.0.2:5000->1.2.3.4:443: i/o timeout", ReasonTimeout},
		{"context deadline exceeded", ReasonTimeout},
		{`Get "https://d111.cloudfront.net/api": read: connection reset by peer`, ReasonNetwork},
		{`Get "https://blocked.example.com/x": dial tcp 1.2.3.4:443: connect: connection refused`, ReasonNetwork},
		{"unexpected JSON shape", ReasonOther},
		// Real provider errors wrap the shared ErrRateLimited sentinel, whose
		// own text must not decide the reason.
		{fmt.Errorf("google flights blocked the request (HTTP 403): %w", ErrRateLimited).Error(), ReasonBlocked},
		{fmt.Errorf("google flights temporarily unavailable (HTTP 503): %w", ErrRateLimited).Error(), ReasonUnavailable},
		{fmt.Errorf("google flights rate-limited (HTTP 429): %w", ErrRateLimited).Error(), ReasonRateLimited},
		{fmt.Errorf("kiwi: HTTP 403: denied: %w", ErrRateLimited).Error(), ReasonBlocked},
		// Google quota refusals and the cooldown that follows them.
		{fmt.Errorf("google flights cooling down: %w", ErrRateLimited).Error(), ReasonRateLimited},
		{fmt.Errorf("google refused further requests until the cooldown ends: %w", ErrRateLimited).Error(), ReasonRateLimited},
		{fmt.Errorf("google flights quota refusal (code 13): %w", ErrRateLimited).Error(), ReasonRateLimited},
		// MIK-11488: Google refusing automated flight searches reads blocked.
		{"google flights blocked the request (code 9); Google turns away automated flight searches", ReasonBlocked},
		{"google flights not asked: Google blocked an earlier request from this machine; retry after 14:32:05 CET (in 812s)", ReasonBlocked},
		// A non-quota rejection is not a rate limit.
		{fmt.Errorf("google flights declined the request (code 3): %w", ErrRateLimited).Error(), ReasonOther},
		// 429 wins wherever it appears.
		{"HTTP 403 then retry got HTTP 429", ReasonRateLimited},
		{"upstream 503, later 429 too many", ReasonRateLimited},
	}
	for _, tc := range cases {
		if got := ClassifyProviderReason(tc.msg); got != tc.want {
			t.Errorf("ClassifyProviderReason(%q) = %q, want %q", tc.msg, got, tc.want)
		}
	}
}

func TestProviderStatusJSONCarriesReason(t *testing.T) {
	blocked, err := json.Marshal(ProviderStatus{ID: "sncf", Status: StatusRateLimited, Error: "HTTP 403 Forbidden"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(blocked), `"reason":"blocked"`) {
		t.Fatalf("failed provider JSON must carry its reason, got %s", blocked)
	}

	ok, _ := json.Marshal(ProviderStatus{ID: "db", Status: StatusOK, Results: 3})
	if strings.Contains(string(ok), "reason") {
		t.Fatalf("a successful provider must not carry a reason, got %s", ok)
	}

	explicit, _ := json.Marshal(ProviderStatus{ID: "x", Status: StatusFailed, Error: "HTTP 403", Reason: ReasonDNS})
	if !strings.Contains(string(explicit), `"reason":"dns"`) {
		t.Fatalf("an explicit reason must be preserved, got %s", explicit)
	}

	// The marshaler must not recurse or drop the existing fields.
	var back map[string]any
	if err := json.Unmarshal(blocked, &back); err != nil {
		t.Fatal(err)
	}
	if back["id"] != "sncf" || back["error"] != "HTTP 403 Forbidden" {
		t.Fatalf("existing fields lost: %s", blocked)
	}
}

func TestEffectiveReasonMatchesJSON(t *testing.T) {
	s := ProviderStatus{Status: StatusFailed, Error: "lookup x: no such host"}
	if s.EffectiveReason() != ReasonDNS {
		t.Fatalf("EffectiveReason = %q, want dns", s.EffectiveReason())
	}
}

func TestPartialCoverageNoteExcludesIntentionalSkips(t *testing.T) {
	statuses := []ProviderStatus{
		{ID: "google", Name: "Google", Status: StatusOK},
		{ID: "kiwi", Name: "Kiwi", Status: StatusTimeout, Error: "context deadline exceeded"},
		{ID: "transavia", Name: "Transavia", Status: StatusSkipped, Error: "not configured"},
		{ID: "easyjet", Name: "easyJet", Status: StatusNotConfigured, Error: "no credentials"},
		{ID: "vueling", Name: "Vueling", Status: StatusDisabled, Error: "disabled"},
	}
	note := PartialCoverageNote(statuses)
	if !strings.Contains(note, "Kiwi") {
		t.Fatalf("failed provider missing from note: %q", note)
	}
	for _, skipped := range []string{"Transavia", "easyJet", "Vueling"} {
		if strings.Contains(note, skipped) {
			t.Errorf("intentionally skipped %s listed as failure: %q", skipped, note)
		}
	}
}

// TransientReason is the one rule livecheck and the date scan share
// (MIK-11488): throttles, blocks and timeouts pass by themselves; any other
// failure, and no reason at all, does not.
func TestTransientReason(t *testing.T) {
	for reason, want := range map[string]bool{
		ReasonRateLimited: true, ReasonBlocked: true, ReasonTimeout: true,
		ReasonUnavailable: false, ReasonDNS: false, ReasonNetwork: false,
		ReasonOther: false, ReasonRouteNotServed: false, "": false,
	} {
		if got := TransientReason(reason); got != want {
			t.Errorf("TransientReason(%q) = %v, want %v", reason, got, want)
		}
	}
}

type statedReason struct{ msg, reason string }

func (e statedReason) Error() string          { return e.msg }
func (e statedReason) ProviderReason() string { return e.reason }

// quietDeadline wraps the deadline sentinel behind text with no timeout words,
// so only the errors.Is check can read it as a timeout.
type quietDeadline struct{}

func (quietDeadline) Error() string { return "slow upstream" }
func (quietDeadline) Unwrap() error { return context.DeadlineExceeded }

// ReasonOf prefers the reason an error states over its words (MIK-11488).
func TestReasonOf(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, ""},
		{"stated, no class word", statedReason{"turned away", ReasonBlocked}, ReasonBlocked},
		{"stated, wrapped", fmt.Errorf("search: %w", statedReason{"HTTP 429", ReasonBlocked}), ReasonBlocked},
		{"deadline", fmt.Errorf("kiwi: %w", context.DeadlineExceeded), ReasonTimeout},
		{"deadline, no timeout words", quietDeadline{}, ReasonTimeout},
		{"plain text falls back", errors.New("HTTP 403 forbidden"), ReasonBlocked},
		{"plain other", errors.New("unexpected JSON shape"), ReasonOther},
	} {
		if got := ReasonOf(tc.err); got != tc.want {
			t.Errorf("%s: ReasonOf = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSwitchedOffNoteNamesOnlySwitchedOffSources(t *testing.T) {
	statuses := []ProviderStatus{
		{ID: "a", Name: "Alpha", Status: StatusDisabled, Error: "cannot be read", FixHint: "leave it out"},
		{ID: "b", Name: "Beta", Status: StatusDisabled, Error: "switched off"},
		{ID: "c", Name: "Gamma", Status: StatusFailed, Error: "HTTP 500"},
		{ID: "d", Name: "Delta", Status: StatusSkipped, Error: "not for this stay"},
	}
	want := "\nAlpha was not asked: cannot be read; leave it out.\nBeta was not asked: switched off."
	if got := SwitchedOffNote(statuses); got != want {
		t.Errorf("SwitchedOffNote = %q, want %q", got, want)
	}
	if got := SwitchedOffNote(statuses[2:]); got != "" {
		t.Errorf("no source is switched off, got %q", got)
	}
}
