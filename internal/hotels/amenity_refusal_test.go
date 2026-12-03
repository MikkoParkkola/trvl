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

// #834: the amenity detail fetch names a Google refusal, and enrichment stops
// starting fetches once one is refused.

func TestFetchHotelAmenities_RefusalReadsAsRateLimited(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"http 429": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) },
		"200 quota body": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(googleQuotaBody))
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			defer srv.Close()
			_, err := fetchHotelAmenitiesWithClient(context.Background(), batchexec.NewTestClient(srv.URL), "ChIJtest")
			if !errors.Is(err, models.ErrRateLimited) {
				t.Fatalf("err = %v, want models.ErrRateLimited", err)
			}
		})
	}
}

func TestEnrichHotelAmenities_StopsAfterRefusal(t *testing.T) {
	var starts atomic.Int32
	orig := fetchHotelAmenitiesFn
	t.Cleanup(func() { fetchHotelAmenitiesFn = orig })
	fetchHotelAmenitiesFn = func(context.Context, string) ([]string, error) {
		starts.Add(1)
		return nil, errGoogleQuota
	}
	hotels := make([]models.HotelResult, 10)
	for i := range hotels {
		hotels[i] = models.HotelResult{HotelID: string(rune('a' + i)), Name: "H"}
	}
	out := enrichHotelAmenities(context.Background(), hotels, 10)
	if len(out) != len(hotels) {
		t.Fatalf("hotels = %d, want all %d kept", len(out), len(hotels))
	}
	// The first batch is already in flight when the refusal lands; nothing
	// after it may start.
	if n := starts.Load(); n > 3 {
		t.Fatalf("detail fetches started = %d, want at most one batch of 3 after a refusal", n)
	}
}

func TestEnrichHotelAmenities_FillsWhenGoogleAnswers(t *testing.T) {
	orig := fetchHotelAmenitiesFn
	t.Cleanup(func() { fetchHotelAmenitiesFn = orig })
	fetchHotelAmenitiesFn = func(context.Context, string) ([]string, error) { return []string{"wifi"}, nil }
	hotels := []models.HotelResult{{HotelID: "a"}, {HotelID: "b"}, {HotelID: "c"}, {HotelID: "d"}}
	out := enrichHotelAmenities(context.Background(), hotels, 10)
	for _, h := range out {
		if len(h.Amenities) == 0 {
			t.Fatalf("hotel %s got no amenities: %+v", h.HotelID, out)
		}
	}
}
