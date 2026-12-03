package hotels

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// #834: a Google refusal after Google already answered part of a list search
// must reach the google_hotels status row, never read as a complete answer.

func googleRowOf(t *testing.T, statuses []models.ProviderStatus) models.ProviderStatus {
	t.Helper()
	for _, st := range statuses {
		if st.ID == "google_hotels" {
			return st
		}
	}
	t.Fatalf("no google_hotels status in %+v", statuses)
	return models.ProviderStatus{}
}

func stubGooglePages(t *testing.T, page func(offset int, sort string) (parseResult, error)) {
	t.Helper()
	// Pinned places keep the auxiliary providers' geocoding offline.
	for _, q := range []string{"Corfu", "Hotel Nowhere"} {
		seedGeoAt(t, q, 39.62, 19.92)
	}
	orig := fetchHotelPageFullFn
	t.Cleanup(func() { fetchHotelPageFullFn = orig })
	fetchHotelPageFullFn = func(_ context.Context, _ *batchexec.Client, _ string, _ HotelSearchOptions, offset int, sort string) (parseResult, error) {
		return page(offset, sort)
	}
}

func googleHotels(prefix string, n int) []models.HotelResult {
	out := make([]models.HotelResult, n)
	for i := range out {
		out[i] = models.HotelResult{Name: fmt.Sprintf("%s %d", prefix, i), Price: 100 + float64(i), Currency: "EUR"}
	}
	return out
}

var errGoogleQuota = fmt.Errorf("google hotel search: %w: %w", models.ErrRateLimited, batchexec.ErrRefused)

// refuseOne answers every Google page with two hotels and an empty next
// page, except the one (offset, sort) request it refuses; it reports whether
// that request ran.
func refuseOne(t *testing.T, offset int, sort string) *bool {
	t.Helper()
	ran := new(bool)
	stubGooglePages(t, func(o int, s string) (parseResult, error) {
		if o == offset && s == sort {
			*ran = true
			return parseResult{}, errGoogleQuota
		}
		if o > pageSize {
			return parseResult{}, nil // end of this sort's results
		}
		return parseResult{Hotels: googleHotels(fmt.Sprintf("s%s-o%d", s, o), 2)}, nil
	})
	return ran
}

func TestSearchHotels_LaterPageRefusalMarksGooglePartial(t *testing.T) {
	ran := refuseOne(t, pageSize, "")
	res, err := SearchHotels(context.Background(), "Corfu", HotelSearchOptions{
		CheckIn: "2027-08-10", CheckOut: "2027-08-17", Currency: "EUR", MaxPages: 3,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !*ran {
		t.Fatal("precondition: the primary sort's second page was never requested")
	}
	row := googleRowOf(t, res.ProviderStatuses)
	if row.Status != models.StatusRateLimited || row.Results == 0 {
		t.Fatalf("google_hotels row = %+v, want rate_limited with the rows Google returned", row)
	}
}

func TestSearchHotels_SecondarySortRefusalMarksGooglePartial(t *testing.T) {
	if len(googleSortOrders) < 2 {
		t.Skip("no secondary sort order configured")
	}
	ran := refuseOne(t, 0, googleSortOrders[1])
	res, err := SearchHotels(context.Background(), "Corfu", HotelSearchOptions{
		CheckIn: "2027-08-10", CheckOut: "2027-08-17", Currency: "EUR", MaxPages: 3,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !*ran {
		t.Fatal("precondition: the secondary sort's first page was never requested")
	}
	row := googleRowOf(t, res.ProviderStatuses)
	if row.Status != models.StatusRateLimited || row.Results == 0 {
		t.Fatalf("google_hotels row = %+v, want rate_limited with the rows Google returned", row)
	}
}

func TestSearchHotels_AnsweredZeroThenRefusedIsRateLimited(t *testing.T) {
	ran := false
	stubGooglePages(t, func(offset int, sort string) (parseResult, error) {
		if offset == 0 && sort == "" {
			return parseResult{}, nil
		}
		ran = true
		return parseResult{}, errGoogleQuota
	})
	res, err := SearchHotels(context.Background(), "Corfu", HotelSearchOptions{
		CheckIn: "2027-08-10", CheckOut: "2027-08-17", Currency: "EUR", MaxPages: 2,
	})
	if !ran {
		t.Fatal("precondition: no request after the empty first page was refused")
	}
	if err != nil {
		if !errors.Is(err, models.ErrRateLimited) {
			t.Fatalf("err = %v, want a rate limit", err)
		}
		return
	}
	if row := googleRowOf(t, res.ProviderStatuses); row.Status != models.StatusRateLimited || row.Results != 0 {
		t.Fatalf("google_hotels row = %+v, want rate_limited with 0 rows", row)
	}
}

func TestSearchHotels_CleanAnswerStaysCheckedHit(t *testing.T) {
	stubGooglePages(t, func(offset int, sort string) (parseResult, error) {
		if offset == 0 {
			return parseResult{Hotels: googleHotels("S"+sort, 2)}, nil
		}
		return parseResult{}, nil
	})
	res, err := SearchHotels(context.Background(), "Corfu", HotelSearchOptions{
		CheckIn: "2027-08-10", CheckOut: "2027-08-17", Currency: "EUR", MaxPages: 2,
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if row := googleRowOf(t, res.ProviderStatuses); row.Status != models.StatusCheckedHit {
		t.Fatalf("google_hotels row = %+v, want checked_hit", row)
	}
}

func TestCoalesce_PartialRefusalOutranksAnyHit(t *testing.T) {
	partial := models.ProviderStatus{ID: "google_hotels", Status: models.StatusRateLimited, Results: 3}
	for _, hits := range []int{1, 999, 1000, 5000} {
		hit := models.ProviderStatus{ID: "google_hotels", Status: models.StatusCheckedHit, Results: hits}
		for _, in := range [][]models.ProviderStatus{{hit, partial}, {partial, hit}} {
			out := coalesceProviderStatuses(in)
			if len(out) != 1 || out[0].Status != models.StatusRateLimited {
				t.Fatalf("hits=%d order=%v: got %+v, want the partial refusal", hits, in, out)
			}
		}
	}
	// A refusal that returned nothing claims nothing: a hit still wins.
	empty := models.ProviderStatus{ID: "google_hotels", Status: models.StatusRateLimited}
	hit := models.ProviderStatus{ID: "google_hotels", Status: models.StatusCheckedHit, Results: 2}
	if out := coalesceProviderStatuses([]models.ProviderStatus{hit, empty}); out[0].Status != models.StatusCheckedHit {
		t.Fatalf("got %+v, want the hit over an empty refusal", out)
	}
}

func TestGoogleRadiusApplied_PartialAnswerCounts(t *testing.T) {
	partial := []models.ProviderStatus{{ID: "google_hotels", Status: models.StatusRateLimited, Results: 3}}
	if !GoogleRadiusApplied(5, partial) {
		t.Fatal("a partial Google answer was narrowed by the radius")
	}
	empty := []models.ProviderStatus{{ID: "google_hotels", Status: models.StatusRateLimited}}
	if GoogleRadiusApplied(5, empty) {
		t.Fatal("a refusal with no rows withheld nothing by radius")
	}
}
