package explore

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11523: an empty explore answer is reported as empty; Google is not
// asked again (one request per user action).
func TestSearchExplore_EmptyAnswerIsNotRetried(t *testing.T) {
	inner := `[null,null,null,[]]`
	entry := fmt.Sprintf(`["wrb.fr",null,%q]`, inner)
	empty := fmt.Sprintf(")]}'\n\n%d\n[%s]\n", len(entry)+2, entry)
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts++
		}
		_, _ = w.Write([]byte(empty))
	}))
	defer srv.Close()
	res, err := SearchExplore(context.Background(), batchexec.NewTestClient(srv.URL), "HEL", ExploreOptions{DepartureDate: "2027-06-15"})
	if err != nil || res == nil || res.Count != 0 {
		t.Fatalf("empty explore: %+v, err %v; want an empty result", res, err)
	}
	if posts != 1 {
		t.Fatalf("explore sent %d requests on an empty answer, want 1", posts)
	}
}

// MIK-11523: explore asks Google once, for the explore data only; it loads no
// Flights page first (that page request cost the page budget for nothing).
func TestSearchExplore_OneRequestNoPageLoad(t *testing.T) {
	gets, posts := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			gets++
			return
		}
		posts++
		_, _ = w.Write([]byte(")]}'\n\n[[\"wrb.fr\",null,null,null,null,[13]],[\"di\",34]]"))
	}))
	defer srv.Close()
	_, _ = SearchExplore(context.Background(), batchexec.NewTestClient(srv.URL), "HEL", ExploreOptions{DepartureDate: "2027-06-15"})
	if gets != 0 || posts != 1 {
		t.Fatalf("explore sent %d page loads and %d explore requests; want 0 and 1", gets, posts)
	}
}

// MIK-11523 EXPL.2: a refused explore says trvl cannot get Google's explore
// data now, with the reason, never "no destinations", and asks the explore
// RPC once.
func TestSearchExplore_RefusalIsNamed(t *testing.T) {
	const body = ")]}'\n\n[[\"wrb.fr\",null,null,null,null,[13]],[\"di\",34]]"
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			return // any page load gets an empty 200
		}
		posts++
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	res, err := SearchExplore(context.Background(), batchexec.NewTestClient(srv.URL), "HEL", ExploreOptions{DepartureDate: "2027-06-15"})
	if err == nil || !strings.Contains(err.Error(), "trvl cannot currently retrieve Google's explore data") || !strings.Contains(err.Error(), "refused") || res != nil {
		t.Fatalf("refused explore: res %+v err %v; want the named refusal", res, err)
	}
	if posts != 1 {
		t.Fatalf("explore RPC sent %d times, want 1", posts)
	}
}

// An HTTP 200 quota body must come back as a rate limit, not a parse error
// or an empty destination list (#821).
func TestDoExploreRequest_QuotaBodyReadsAsRateLimited(t *testing.T) {
	bodies := map[string]string{
		"wrb status 13":     ")]}'\n\n[[\"wrb.fr\",null,null,null,null,[13]],[\"di\",34]]",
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

			encoded := EncodeExplorePayload("HEL", ExploreOptions{DepartureDate: "2026-06-15"})
			res, err := doExploreRequest(context.Background(), batchexec.NewTestClient(srv.URL), encoded)
			if !errors.Is(err, models.ErrRateLimited) {
				t.Fatalf("err = %v (result %+v), want models.ErrRateLimited", err, res)
			}
		})
	}
}
