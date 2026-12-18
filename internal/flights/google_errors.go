package flights

import (
	"errors"
	"fmt"
	"strings"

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
// call it a quota (MIK-11488). Every code wraps the rate-limited sentinel, which
// is the typed retry status and what the probe gate reads. The reason shown to
// the user is classified apart, from the message text: a refusal (code 13) reads
// rate_limited and any other rejected code reads other.
func googleWrbError(code int) error {
	if code == 13 {
		return fmt.Errorf("google flights refused the request (code %d, reason not published): %w", code, models.ErrRateLimited)
	}
	return fmt.Errorf("google flights declined the request (code %d): %w", code, models.ErrRateLimited)
}

// googleDeclinedIn reports whether a finished flight search records that Google
// itself refused or declined it, and the text it gave. It reads the
// google_flights provider status of a search that was really sent: a status that
// only says the search was not sent (a skip inside this command) is not a decline
// of its own and is not reported here. A search that joined another's in-flight
// search learns of its decline this way.
func googleDeclinedIn(res *models.FlightSearchResult) (string, bool) {
	if res == nil {
		return "", false
	}
	for _, s := range res.ProviderStatuses {
		if s.ID == "google_flights" && s.Status == models.StatusRateLimited &&
			!strings.HasPrefix(s.Error, googleNotSentPrefix) {
			return s.Error, true
		}
	}
	return "", false
}

// googleSkippedIn reports whether a finished flight search shows that its Google
// part was skipped, not asked: the command it ran under had met a decline.
func googleSkippedIn(res *models.FlightSearchResult) bool {
	if res == nil {
		return false
	}
	for _, s := range res.ProviderStatuses {
		if s.ID == "google_flights" && strings.HasPrefix(s.Error, googleNotSentPrefix) {
			return true
		}
	}
	return false
}

// googleNotSentPrefix starts the message of a search skipped because its
// command already met a decline.
const googleNotSentPrefix = "google flights not sent"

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
