package flights

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// Google can refuse the grid with HTTP 200 and a quota body. The grid must
// name that as a rate limit before parsing, never as a parse error or an
// empty grid that suggests a narrower date range (#821).
func TestSearchPriceGrid_QuotaBodyReadsAsRateLimited(t *testing.T) {
	bodies := map[string]string{
		"wrb status 13":     ")]}'\n\n[[\"wrb.fr\",null,null,null,null,[13]],[\"di\",34]]",
		"rate-limit object": ")]}'\n\n[[\"wrb.fr\",\"rpc\",\"{\\\"error\\\":{\\\"code\\\":429,\\\"status\\\":\\\"RESOURCE_EXHAUSTED\\\"}}\",null,null,null]]",
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			if !batchexec.QuotaRefusal(http.StatusOK, []byte(body)) {
				t.Fatal("precondition: batchexec does not read the body as a quota refusal")
			}
			batchexec.ResetCityCache()
			t.Cleanup(batchexec.ResetCityCache)
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "GetCalendarGrid") {
					_, _ = w.Write([]byte(body))
					return
				}
				_, _ = w.Write([]byte(calendarCityBody))
			}))
			defer ts.Close()

			grid, err := searchPriceGridWithClient(context.Background(), batchexec.NewTestClient(ts.URL), "HEL", "BCN", GridOptions{
				DepartFrom: "2027-03-01", DepartTo: "2027-03-03",
			})
			if !errors.Is(err, models.ErrRateLimited) {
				t.Fatalf("err = %v, want models.ErrRateLimited", err)
			}
			if grid == nil || strings.Contains(grid.Error, "narrower") || strings.Contains(err.Error(), "narrower") {
				t.Fatalf("refusal suggests a narrower date range: grid=%+v err=%v", grid, err)
			}
			// MIK-11523 GRID.4: the refusal says trvl cannot get the grid now
			// and points to the per-date search.
			for _, want := range []string{"trvl cannot currently retrieve the Google grid", "trvl dates --round-trip"} {
				if !strings.Contains(err.Error(), want) || !strings.Contains(grid.Error, want) {
					t.Fatalf("refusal err %q / grid error %q lacks %q", err, grid.Error, want)
				}
			}
		})
	}
}
