package flights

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

// MIK-11523 STOP.1: a refusal whose answer is cut inside its JSON envelope,
// after the refusal record, still reads as a refusal: the caller is told
// why, one grid request was sent, and the right pause is armed. A status-13
// row pauses the RPCs only, so the Flights page still goes out; a rate-limit
// object pauses every Google call, the page included.
func TestSearchPriceGrid_CutShortRefusalArmsThePause(t *testing.T) {
	for _, tc := range []struct {
		name, cut string
		pageAsked bool
	}{
		{"wrb status 13", ")]}'\n\n[[\"wrb.fr\",null,null,null,null,[13]],[\"di\",34],[\"af.httprm\",3", true},
		{"rate-limit object", ")]}'\n\n[[\"wrb.fr\",\"rpc\",\"{\\\"error\\\":{\\\"code\\\":429,\\\"status\\\":\\\"RESOURCE_EXHAUSTED\\\"}}\",null,null,null],[\"di\",4", false},
	} {
		t.Run(tc.name, func(t *testing.T) { cutShortGridRefusal(t, tc.cut, tc.pageAsked) })
	}
}

func cutShortGridRefusal(t *testing.T, row string, pageAsked bool) {
	batchexec.ResetCityCache()
	t.Cleanup(batchexec.ResetCityCache)
	var grids, pages atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/travel/flights" {
			pages.Add(1)
			return
		}
		if !strings.Contains(r.URL.Path, "GetCalendarGrid") {
			_, _ = w.Write([]byte(calendarCityBody))
			return
		}
		grids.Add(1)
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 100000\r\n\r\n" + row)
		_ = buf.Flush()
		_ = conn.Close()
	}))
	defer ts.Close()
	client := batchexec.NewTestClient(ts.URL)
	opts := GridOptions{DepartFrom: "2027-03-01", DepartTo: "2027-03-03"}
	for i := 0; i < 2; i++ {
		_, err := searchPriceGridWithClient(context.Background(), client, "HEL", "BCN", opts)
		if err == nil || !strings.Contains(err.Error(), "trvl cannot currently retrieve the Google grid") {
			t.Fatalf("grid %d: err %v; want the named refusal", i+1, err)
		}
	}
	if n := grids.Load(); n != 1 {
		t.Fatalf("grid requests sent: %d, want 1 (the second must meet the pause)", n)
	}
	_, _ = client.FetchFlightsPage(context.Background(), "https://www.google.com/travel/flights?tfs=x")
	if got := pages.Load() == 1; got != pageAsked {
		t.Fatalf("Flights page asked after the refusal: %v, want %v (which pause armed)", got, pageAsked)
	}
}
