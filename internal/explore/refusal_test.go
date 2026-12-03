package explore

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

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
