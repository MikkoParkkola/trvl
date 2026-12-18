package flights

import (
	"errors"
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Google Flights error wording lives here so every path names a refusal the
// same way, and the provider reason reads rate_limited for a quota refusal or
// cooldown rather than other or blocked (MIK-8036).

// googleRequestError describes a Google Flights request that was not answered:
// skipped during a cooldown, or failed in transport. A cooldown skip keeps the
// batchexec error in the chain, so its retry time reaches the user.
func googleRequestError(err error) error {
	if errors.Is(err, batchexec.ErrRefused) {
		return fmt.Errorf("google flights cooling down: %w: %w", models.ErrRateLimited, err)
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
// status. Nobody has recorded what Google means by status 13, so the message
// says that Google refused the request and that it gave no reason; it does not
// call it a quota (MIK-11488). Every code wraps the rate-limited sentinel, so the
// provider reason and the probe gate read it as a throttle.
func googleWrbError(code int) error {
	if code == 13 {
		return fmt.Errorf("google flights refused the request (code %d, reason not published): %w", code, models.ErrRateLimited)
	}
	return fmt.Errorf("google flights declined the request (code %d): %w", code, models.ErrRateLimited)
}

// googleDeclinedEarlierError is returned, without a request, for a Google search
// of a command whose earlier Google search was refused, declined or skipped for
// a running cooldown. It reports the recorded cause as it was first stated and
// claims nothing more than that, so a skipped leg is not read as a fresh refusal
// of its own.
func googleDeclinedEarlierError(cause string) error {
	if cause == "" {
		return fmt.Errorf("google flights not sent: an earlier Google search of this command was not answered: %w", models.ErrRateLimited)
	}
	return fmt.Errorf("google flights not sent: an earlier Google search of this command was not answered (%s): %w", cause, models.ErrRateLimited)
}
