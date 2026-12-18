package models

import (
	"fmt"
	"testing"
)

// MIK-11488: the reason is read from the message text (the wrapped sentinel's own
// text is stripped first), so a message that drops the word "quota" must still
// read as rate_limited. These are the Google Flights messages the code produces
// now: a refusal with a status and no reason, a decline, and a search that was
// not sent because its command already met one.
func TestGoogleFlightsRefusalMessagesReadAsRateLimited(t *testing.T) {
	for _, msg := range []string{
		fmt.Errorf("google flights refused the request (code 13, reason not published): %w", ErrRateLimited).Error(),
		fmt.Errorf("google flights declined the request (code 9): %w", ErrRateLimited).Error(),
		fmt.Errorf("google flights not sent: an earlier Google search of this command was not answered (google flights declined the request (code 9)): %w", ErrRateLimited).Error(),
		fmt.Errorf("google flights not sent: an earlier Google search of this command was not answered: %w", ErrRateLimited).Error(),
	} {
		if got := ClassifyProviderReason(msg); got != ReasonRateLimited {
			t.Errorf("reason for %q = %q, want %q", msg, got, ReasonRateLimited)
		}
	}
}

// Guard: an unrelated message that merely says "refused" is not swept in.
func TestOtherRefusalsKeepTheirReason(t *testing.T) {
	if got := ClassifyProviderReason("dial tcp 10.0.0.1:443: connect: connection refused"); got != ReasonNetwork {
		t.Errorf("connection refused read as %q, want %q", got, ReasonNetwork)
	}
	if got := ClassifyProviderReason("kiwi refused the request: unexpected thing"); got == ReasonRateLimited {
		t.Errorf("a non-Google refusal read as rate_limited")
	}
}
