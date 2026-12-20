package flights

import (
	"errors"
	"fmt"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Google Flights error wording lives here so every path names a refusal the
// same way. Google turns away automated flight searches (wrb.fr status 9 or
// 13, HTTP 403) while serving a person's browser, so those read "blocked"
// (MIK-11488). MIK-8036 had made them read rate_limited on the premise that
// status 13 means a quota; nothing on record supports that premise.

// googleBlockedError is a Google Flights refusal. Error() is trvl's own
// sentence only, so the shared sentinel's "rate-limited or temporarily
// unavailable" text never reaches the user; Unwrap keeps
// models.ErrRateLimited (retryable status, probe skip, round-trip soft
// degrade) and the cause, such as batchexec.ErrRefused for a skipped call.
type googleBlockedError struct {
	msg   string
	cause error
}

func (e googleBlockedError) Error() string { return e.msg }

// ProviderReason states the reason from the type, so a reworded message keeps
// reading blocked (models.ReasonOf).
func (e googleBlockedError) ProviderReason() string { return models.ReasonBlocked }

func (e googleBlockedError) Unwrap() []error {
	if e.cause == nil {
		return []error{models.ErrRateLimited}
	}
	return []error{models.ErrRateLimited, e.cause}
}

// googleNotAsked describes a Google Flights call that was not sent because an
// earlier Google refusal on this machine still holds. The gate is shared with
// other Google endpoints, so it does not claim Flights was the one refused.
// The retry clock batchexec appends ("; retry after ...") is kept.
func googleNotAsked(err error) error {
	msg := err.Error()
	clock := ""
	if i := strings.Index(msg, "; retry after "); i >= 0 {
		clock = msg[i:]
	}
	return googleBlockedError{msg: "google flights not asked: Google blocked an earlier request from this machine" + clock, cause: err}
}

// googleRequestError describes a Google Flights request that was not answered:
// skipped while an earlier refusal holds, or failed in transport.
func googleRequestError(err error) error {
	if errors.Is(err, batchexec.ErrRefused) {
		return googleNotAsked(err)
	}
	return fmt.Errorf("request failed: %w", err)
}

// googleNonFlightError describes an HTTP 200 whose payload is not flights: a
// wrb.fr status row, a rate-limit error object, or a challenge page.
func googleNonFlightError(body []byte) error {
	if code, ok := batchexec.WrbStatus(body); ok && code > 0 {
		return googleWrbError(code)
	}
	if batchexec.QuotaRefusal(200, body) {
		return fmt.Errorf("google flights quota refusal (rate-limit error object): %w", models.ErrRateLimited)
	}
	return fmt.Errorf("google flights returned a non-flight error/challenge payload: %w", models.ErrRateLimited)
}

// googleWrbError describes a Google Flights rejection carried as a wrb.fr
// status. Status 9 and 13 are Google turning the automated search away; any
// other code is a plain rejection.
func googleWrbError(code int) error {
	if code == 9 || code == 13 {
		return googleBlockedError{msg: fmt.Sprintf("google flights blocked the request (code %d); Google turns away automated flight searches", code)}
	}
	return fmt.Errorf("google flights declined the request (code %d): %w", code, models.ErrRateLimited)
}
