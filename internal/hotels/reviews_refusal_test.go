package hotels

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// The review batchexecute path must name an HTTP 200 quota body as a rate
// limit before decoding it (#821).
func TestGetReviewsViaBatchExecute_QuotaBodyReadsAsRateLimited(t *testing.T) {
	bodies := map[string]string{
		"wrb status 13":     googleQuotaBody,
		"rate-limit object": ")]}'\n\n[[\"wrb.fr\",\"rpc\",\"{\\\"error\\\":{\\\"code\\\":429,\\\"status\\\":\\\"RESOURCE_EXHAUSTED\\\"}}\",null,null,null]]",
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			if !batchexec.QuotaRefusal(http.StatusOK, []byte(body)) {
				t.Fatal("precondition: batchexec does not read the body as a quota refusal")
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()

			_, err := getReviewsViaBatchExecute(context.Background(), batchexec.NewTestClient(srv.URL), "ChIJtest", ReviewOptions{Limit: 5})
			if !errors.Is(err, models.ErrRateLimited) {
				t.Fatalf("err = %v, want models.ErrRateLimited", err)
			}
		})
	}
}

// A refused review lookup must not fall through to the entity-page scrape:
// that is a second Google request inside the cooldown the refusal armed.
func TestGetHotelReviewsWithClient_RefusalSkipsPageScrape(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(googleQuotaBody))
	}))
	defer srv.Close()

	client := batchexec.NewTestClient(srv.URL)
	_, err := getHotelReviewsWithClient(context.Background(), client, "ChIJtest", ReviewOptions{Limit: 5, Sort: "newest"})
	if !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("err = %v, want models.ErrRateLimited", err)
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("upstream requests = %d, want 1 (no page scrape after a refusal)", n)
	}

	// Inside the cooldown the client skips the request; that skip is a
	// rate limit too, never a page-scrape fallback's own error.
	_, err = getHotelReviewsWithClient(context.Background(), client, "ChIJtest", ReviewOptions{Limit: 5, Sort: "newest"})
	if !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("cooldown err = %v, want models.ErrRateLimited", err)
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("upstream requests = %d after a cooldown call, want 1", n)
	}
}
