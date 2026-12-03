package flights

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Google can refuse with HTTP 200 and a quota body. The grid must name that
// as a rate limit before parsing, never as a parse error or an empty grid
// that suggests a narrower date range (#821).
func TestPriceGridRefusal_QuotaBodiesReadAsRateLimited(t *testing.T) {
	bodies := map[string]string{
		"wrb status 13":     googleQuotaStatus13Body,
		"rate-limit object": googleRateLimitObjectBody,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			if !batchexec.QuotaRefusal(http.StatusOK, []byte(body)) {
				t.Fatal("precondition: batchexec does not read the body as a quota refusal")
			}
			err := priceGridRefusal(http.StatusOK, []byte(body))
			if !errors.Is(err, models.ErrRateLimited) {
				t.Fatalf("err = %v, want models.ErrRateLimited", err)
			}
			if strings.Contains(err.Error(), "narrower") {
				t.Fatalf("refusal suggests a narrower date range: %v", err)
			}
		})
	}
}

func TestPriceGridRefusal_PassesAnswers(t *testing.T) {
	if err := priceGridRefusal(http.StatusOK, []byte(`)]}'`+"\n\n"+`[["wrb.fr","x","[]"]]`)); err != nil {
		t.Fatalf("a normal answer was refused: %v", err)
	}
	if err := priceGridRefusal(http.StatusTooManyRequests, nil); !errors.Is(err, models.ErrRateLimited) {
		t.Fatalf("429 err = %v, want rate limited", err)
	}
}

const (
	googleQuotaStatus13Body   = ")]}'\n\n[[\"wrb.fr\",null,null,null,null,[13]],[\"di\",34]]"
	googleRateLimitObjectBody = ")]}'\n\n[[\"wrb.fr\",\"rpc\",\"{\\\"error\\\":{\\\"code\\\":429,\\\"status\\\":\\\"RESOURCE_EXHAUSTED\\\"}}\",null,null,null]]"
)
