package hotels

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// slowGoogle runs a search in which Google answers its first pages at once and
// then hangs until it is stopped; other says what another source finds.
func slowGoogle(t *testing.T, pages int, patience time.Duration, other ...models.HotelResult) (*models.HotelSearchResult, error) {
	t.Helper()
	return slowGoogleForBrand(t, "", pages, patience, other...)
}

func slowGoogleForBrand(t *testing.T, brand string, pages int, patience time.Duration, other ...models.HotelResult) (*models.HotelSearchResult, error) {
	t.Helper()
	t.Setenv("TRVL_PROVIDER_TIMEOUT", "")
	fetch, booking, budget, brk, rate := fetchHotelPageFullFn, SearchBooking, googleHotelsPatience, hotelBreaker, HotelRateManager
	t.Cleanup(func() {
		fetchHotelPageFullFn, SearchBooking, googleHotelsPatience, hotelBreaker, HotelRateManager = fetch, booking, budget, brk, rate
	})
	hotelBreaker = breaker.NewWithConfig(1, time.Minute)
	googleHotelsPatience = 100 * time.Millisecond
	HotelRateManager = NewRateManager()
	fetchHotelPageFullFn = func(ctx context.Context, _ *batchexec.Client, _ string, _ HotelSearchOptions, offset int) (parseResult, error) {
		if offset/pageSize < pages {
			return parseResult{Hotels: []models.HotelResult{{Name: "Hotel Google", Price: 100, Currency: "EUR"}}}, nil
		}
		select {
		case <-ctx.Done():
			return parseResult{}, ctx.Err()
		case <-time.After(patience):
			return parseResult{Hotels: []models.HotelResult{{Name: "Hotel Patience", Price: 90, Currency: "EUR"}}}, nil
		}
	}
	SearchBooking = func(context.Context, string, HotelSearchOptions) ([]models.HotelResult, error) {
		return other, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	return SearchHotels(ctx, "Ischia "+t.Name(), HotelSearchOptions{
		CheckIn: "2027-09-03", CheckOut: "2027-09-08", Currency: "EUR", MaxPages: pages + 1,
		Providers: []string{"google_hotels", "booking"}, CenterLat: 40.73, CenterLon: 13.96, Brand: brand,
	})
}

func googleRow(res *models.HotelSearchResult) models.ProviderStatus {
	for _, s := range res.ProviderStatuses {
		if s.ID == "google_hotels" {
			return s
		}
	}
	return models.ProviderStatus{}
}

var elsewhere = models.HotelResult{Name: "Hotel Elsewhere", Price: 120, Currency: "EUR"}

// A Google page that never answers must not cost the user what the other
// sources found (MIK-11819).
func TestAHangingGoogleKeepsTheOtherSourcesHotels(t *testing.T) {
	res, err := slowGoogle(t, 0, time.Hour, elsewhere)
	if err != nil {
		t.Fatalf("the search lost everything to a hanging Google: %v", err)
	}
	if len(res.Hotels) != 1 || res.Hotels[0].Name != "Hotel Elsewhere" {
		t.Errorf("hotels = %+v, want the one the other source found", res.Hotels)
	}
	if st := googleRow(res); st.Status != models.StatusTimeout {
		t.Errorf("google status %+v, want timeout", st)
	}
	if n := HotelRateManager.getStats("google").recent429s; n != 0 {
		t.Errorf("running out of time was counted as %d refusals", n)
	}
}

func TestALateSecondGooglePageKeepsTheFirst(t *testing.T) {
	res, err := slowGoogle(t, 1, time.Hour, elsewhere)
	if err != nil || len(res.Hotels) != 2 {
		t.Fatalf("result %+v, err %v; want Google's first page and the other source's hotel", res, err)
	}
	if st := googleRow(res); st.Status != models.StatusTimeout || st.Results != 1 {
		t.Errorf("google status %+v, want timeout with the 1 hotel it gave", st)
	}
}

// With nothing from the others, a slow Google is worth waiting for.
func TestASlowGoogleIsWaitedForWhenItIsTheOnlyHope(t *testing.T) {
	res, err := slowGoogle(t, 0, 400*time.Millisecond)
	if err != nil || len(res.Hotels) != 1 || res.Hotels[0].Name != "Hotel Patience" {
		t.Fatalf("result %+v, err %v; want the slow Google page", res, err)
	}
}

// Hotels the filters will drop are nothing from the others.
func TestASlowGoogleIsWaitedForWhenTheOthersDoNotMatch(t *testing.T) {
	res, err := slowGoogleForBrand(t, "patience", 0, 400*time.Millisecond, elsewhere)
	if err != nil || len(res.Hotels) != 1 || res.Hotels[0].Name != "Hotel Patience" {
		t.Fatalf("result %+v, err %v; want the slow Google page", res, err)
	}
}

// A page that ends just as the time runs out leaves the rest unasked: that is
// a partial answer too, and a refusal at that moment stays a refusal.
func TestTheEndOfGooglesTimeIsReadExactly(t *testing.T) {
	for name, tc := range map[string]struct {
		second error
		want   string
	}{
		"between pages": {nil, models.StatusTimeout},
		"refusal":       {models.ErrRateLimited, models.StatusRateLimited},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TRVL_PROVIDER_TIMEOUT", "")
			fetch, booking, wait, rate := fetchHotelPageFullFn, SearchBooking, googleHotelsPatience, HotelRateManager
			t.Cleanup(func() {
				fetchHotelPageFullFn, SearchBooking, googleHotelsPatience, HotelRateManager = fetch, booking, wait, rate
			})
			googleHotelsPatience, HotelRateManager = 50*time.Millisecond, NewRateManager()
			SearchBooking = func(context.Context, string, HotelSearchOptions) ([]models.HotelResult, error) {
				return []models.HotelResult{elsewhere}, nil
			}
			fetchHotelPageFullFn = func(ctx context.Context, _ *batchexec.Client, _ string, _ HotelSearchOptions, offset int) (parseResult, error) {
				if tc.second == nil || offset > 0 {
					<-ctx.Done() // the time runs out while this page is read
				}
				if offset > 0 && tc.second != nil {
					return parseResult{}, tc.second
				}
				return parseResult{Hotels: []models.HotelResult{{Name: "Hotel Google", Price: 100, Currency: "EUR"}}}, nil
			}
			res, err := SearchHotels(t.Context(), "Ischia "+t.Name(), HotelSearchOptions{
				CheckIn: "2027-09-03", CheckOut: "2027-09-08", Currency: "EUR", MaxPages: 2,
				Providers: []string{"google_hotels", "booking"}, CenterLat: 40.73, CenterLon: 13.96,
			})
			if err != nil {
				t.Fatal(err)
			}
			if st := googleRow(res); st.Status != tc.want || st.Results != 1 {
				t.Errorf("google status %+v, want %s with 1 hotel", st, tc.want)
			}
		})
	}
}
