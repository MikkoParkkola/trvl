package hotels

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

// When batchexecute answers with no reviews, the page scrape runs; a 429
// there is a rate limit, not a plain status failure.
func TestGetHotelReviewsWithClient_PageScrape429ReadsAsRateLimited(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(")]}'\n\n[[\"wrb.fr\",\"ocp93e\",\"[]\",null,null,null,\"generic\"]]" + strings.Repeat(" ", 60)))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	_, err := getHotelReviewsWithClient(context.Background(), batchexec.NewTestClient(srv.URL), "ChIJtest", ReviewOptions{Limit: 5, Sort: "newest"})
	if !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("err = %v, want models.ErrRateLimited", err)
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
	// The skip must come from the batchexecute call itself, not a page-scrape
	// fallback that happens to be skipped by the same cooldown.
	if !strings.Contains(err.Error(), "review batchexecute request") {
		t.Fatalf("cooldown err = %v, want the batchexecute skip, not a fallback error", err)
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("upstream requests = %d after a cooldown call, want 1", n)
	}
}

// A plain refusal on the RPC (a 403, which arms no cooldown) still lets the
// page scrape try; when the scrape fails too, the recorded refusal is what
// the lookup reports, not the scrape's own error (#834).
func TestGetHotelReviewsWithClient_PlainRefusalSurvivesScrapeFailure(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	_, err := getHotelReviewsWithClient(context.Background(), batchexec.NewTestClient(srv.URL), "ChIJtest", ReviewOptions{Limit: 5, Sort: "newest"})
	if !errors.Is(err, batchexec.ErrBlocked) {
		t.Fatalf("err = %v, want the RPC's block kept over the scrape's 404", err)
	}
	if n := hits.Load(); n != 2 {
		t.Fatalf("upstream requests = %d, want 2 (a plain refusal still tries the scrape)", n)
	}
}
