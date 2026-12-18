package models

import (
	"fmt"
	"testing"
)

// MIK-11488: the reason is read from the message text (the wrapped sentinel's own
// text is stripped first), so a message that drops the word "quota" must still
// read as rate_limited. These are the Google Flights messages that read as a
// throttle: a refusal with a status and no reason (code 13), and a search that
// was not sent because its command already met one. A plain "declined" rejection
// (a status other than 13, such as 3 or 9) keeps reading as "other", as the table
// in provider_reason_test.go pins.
func TestGoogleFlightsRefusalMessagesReadAsRateLimited(t *testing.T) {
	for _, msg := range []string{
		fmt.Errorf("google flights refused the request (code 13, reason not published): %w", ErrRateLimited).Error(),
		fmt.Errorf("google flights not sent: an earlier Google search of this command was not answered (google flights declined the request (code 9)): %w", ErrRateLimited).Error(),
		fmt.Errorf("google flights not sent: an earlier Google search of this command was not answered: %w", ErrRateLimited).Error(),
	} {
		if got := ClassifyProviderReason(msg); got != ReasonRateLimited {
			t.Errorf("reason for %q = %q, want %q", msg, got, ReasonRateLimited)
		}
	}
	declined := fmt.Errorf("google flights declined the request (code 9): %w", ErrRateLimited).Error()
	if got := ClassifyProviderReason(declined); got != ReasonOther {
		t.Errorf("reason for %q = %q, want %q (a rejection that is not code 13)", declined, got, ReasonOther)
	}
}

// A skipped search keeps the reason of the cause it names: a block stays a
// block and an outage stays an outage; only a skip with no readable cause reads
// as a throttle. The first cause is what the user needs.
func TestSkippedSearchKeepsTheReasonOfItsCause(t *testing.T) {
	skipped := func(cause string) string {
		return fmt.Errorf("google flights not sent: an earlier Google search of this command was not answered (%s): %w", cause, ErrRateLimited).Error()
	}
	for _, tc := range []struct {
		cause string
		want  string
	}{
		{fmt.Errorf("google flights blocked the request (HTTP 403): %w", ErrRateLimited).Error(), ReasonBlocked},
		{fmt.Errorf("google flights temporarily unavailable (HTTP 503): %w", ErrRateLimited).Error(), ReasonUnavailable},
		{fmt.Errorf("google flights returned a non-flight error/challenge payload: %w", ErrRateLimited).Error(), ReasonBlocked},
		{fmt.Errorf("google flights cooling down: %w: retry after 05:00:00 UTC", ErrRateLimited).Error(), ReasonRateLimited},
		{fmt.Errorf("google flights declined the request (code 9): %w", ErrRateLimited).Error(), ReasonRateLimited},
	} {
		if got := ClassifyProviderReason(skipped(tc.cause)); got != tc.want {
			t.Errorf("skip with cause %q reads %q, want %q", tc.cause, got, tc.want)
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
