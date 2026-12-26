package flights

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"golang.org/x/time/rate"
)

// MIK-11544: Kiwi reports a search that failed on its side inside a normal
// reply, with no itineraries. Read as "no flights", it hid fares.

// The three replies of the stand-in Kiwi, in the shape of real ones.
const (
	kiwiFails   = `{"query":"AMS","currency":null,"passengers":null,"resultsCount":0,"itineraries":[],"searchTimeMs":5,"error":"Something went wrong."}`
	kiwiNone    = `{"currency":"EUR","resultsCount":0,"itineraries":[]}`
	kiwiFlights = `{"currency":"EUR","resultsCount":1,"itineraries":[{"id":"a","price":132,"outbound":{"from":"AMS","to":"LIS"}}]}`
)

// kiwiDesk gives each search the next reply, the last one repeating.
type kiwiDesk struct {
	replies  []string
	searches int
}

func (k *kiwiDesk) RoundTrip(req *http.Request) (*http.Response, error) {
	asked, _ := io.ReadAll(req.Body)
	if name := req.Header.Get("User-Agent"); name != "trvl/1.0" {
		return nil, fmt.Errorf("asked as %q: Kiwi fails searches that do not name trvl", name)
	}
	payload := kiwiNone
	if strings.Contains(string(asked), "search-flight") {
		payload = k.replies[min(k.searches, len(k.replies)-1)]
		k.searches++
	}
	text, _ := json.Marshal(payload)
	body := `{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":` + string(text) + `}]}}`
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func askKiwiDesk(t *testing.T, ctx context.Context, pause time.Duration, replies ...string) (searches, found int, err error) {
	t.Helper()
	k := &kiwiDesk{replies: replies}
	client, limiter, wait := kiwiClient, kiwiLimiter, kiwiRetryPause
	defer func() { kiwiClient, kiwiLimiter, kiwiRetryPause = client, limiter, wait }()
	kiwiClient, kiwiLimiter, kiwiRetryPause = &http.Client{Transport: k}, rate.NewLimiter(rate.Inf, 1), pause
	list, err := SearchKiwiFlights(ctx, "AMS", "LIS", "2027-02-10", "EUR", SearchOptions{Adults: 1})
	return k.searches, len(list), err
}

func TestASearchKiwiFailedIsAskedAgain(t *testing.T) {
	for name, tc := range map[string]struct {
		replies         []string
		searches, found int
		failed          bool
	}{
		"flights at once":              {[]string{kiwiFlights}, 1, 1, false},
		"failed, then flights":         {[]string{kiwiFails, kiwiFlights}, 2, 1, false},
		"failed twice, then flights":   {[]string{kiwiFails, kiwiFails, kiwiFlights}, 3, 1, false},
		"failed three times, no more":  {[]string{kiwiFails}, 3, 0, true},
		"no flights, and that is that": {[]string{kiwiNone, kiwiFlights}, 1, 0, false},
		"failed, then no flights":      {[]string{kiwiFails, kiwiNone}, 2, 0, false},
	} {
		searches, found, err := askKiwiDesk(t, t.Context(), time.Millisecond, tc.replies...)
		if searches != tc.searches || found != tc.found || errors.Is(err, errKiwiSearchFailed) != tc.failed || (err != nil) != tc.failed {
			t.Errorf("%s: %d searches, %d flights, err %v; want %d, %d, failed %v", name, searches, found, err, tc.searches, tc.found, tc.failed)
		}
	}
}

// A search that stays failed is a failed source, never an empty answer.
func TestAFailedKiwiSearchIsNotNoFlights(t *testing.T) {
	_, _, err := askKiwiDesk(t, t.Context(), time.Millisecond, kiwiFails)
	if err == nil || !strings.Contains(err.Error(), "Something went wrong.") {
		t.Fatalf("err = %v, want Kiwi's own words", err)
	}
	if st := models.ClassifyProviderError(err); st == models.StatusCheckedNoHit || st == models.StatusOK || st == models.StatusSkipped {
		t.Errorf("status %q reads as an answer", st)
	}
}

// Only that failure is asked again: a reply trvl cannot read is not.
func TestAnUnreadableKiwiReplyIsNotAskedAgain(t *testing.T) {
	if searches, _, err := askKiwiDesk(t, t.Context(), time.Millisecond, `{"resultsCount":3,"itineraries":[]}`); searches != 1 || !errors.Is(err, models.ErrParseFailed) {
		t.Errorf("%d searches, err %v; want one, unreadable", searches, err)
	}
}

// With no time for another try the failure comes back at once.
func TestAFailedKiwiSearchWithoutTimeIsNotAskedAgain(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	began := time.Now()
	searches, _, err := askKiwiDesk(t, ctx, time.Hour, kiwiFails, kiwiFlights)
	if took := time.Since(began); searches != 1 || !errors.Is(err, errKiwiSearchFailed) || took > 20*time.Second {
		t.Errorf("%d searches, err %v after %v; want one, failed, at once", searches, err, took)
	}
}
