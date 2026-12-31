package hotels

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestParseHotelProviders(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    string
		wantErr string
	}{
		{name: "empty means every source", raw: "", want: ""},
		{name: "list is lowercased, trimmed, deduped", raw: " Booking , trivago,booking", want: "booking,trivago"},
		{name: "google alias maps to the source id", raw: "google,agoda", want: "google_hotels,agoda"},
		{name: "anyplace stays accepted for old scripts", raw: "trivago,anyplace", want: "trivago,anyplace"},
		{name: "unknown id lists the valid ones", raw: "booking,nope", wantErr: `unsupported provider "nope" (valid: `},
		{name: "delimiters only is an error, not every source", raw: " , ,", wantErr: "empty --provider list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseHotelProviders(tt.raw)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if strings.Join(got, ",") != tt.want {
				t.Fatalf("got %v, want %q", got, tt.want)
			}
		})
	}
}

func TestHotelSearchKey_SeparatesProviderSelection(t *testing.T) {
	base := HotelSearchOptions{CheckIn: "2027-03-01", CheckOut: "2027-03-03"}
	all := hotelSearchKey("Rome", base)

	picked := base
	picked.Providers = []string{"booking"}
	if hotelSearchKey("Rome", picked) == all {
		t.Fatal("a provider-restricted search shares a key with the full search")
	}
	slow := base
	slow.ProviderTimeout = 3 * time.Second
	if hotelSearchKey("Rome", slow) == all {
		t.Fatal("a search with its own provider timeout shares a key with the default one")
	}

	// The key follows the effective timeout, so an unset option under two
	// different TRVL_PROVIDER_TIMEOUT values must not share one.
	t.Setenv("TRVL_PROVIDER_TIMEOUT", "4s")
	k4 := hotelSearchKey("Rome", base)
	t.Setenv("TRVL_PROVIDER_TIMEOUT", "5s")
	if hotelSearchKey("Rome", base) == k4 {
		t.Fatal("different env timeouts share a key")
	}
	explicit := base
	explicit.ProviderTimeout = 5 * time.Second
	if hotelSearchKey("Rome", explicit) != hotelSearchKey("Rome", base) {
		t.Fatal("an explicit 5s and an env 5s are the same search and should share a key")
	}

	// Unset (Google unbounded) and an explicit value equal to the default
	// (Google bounded too) are different searches.
	t.Setenv("TRVL_PROVIDER_TIMEOUT", "")
	tenSeconds := base
	tenSeconds.ProviderTimeout = hotelAuxProviderTimeout
	if hotelSearchKey("Rome", tenSeconds) == hotelSearchKey("Rome", base) {
		t.Fatal("an unset timeout and an explicit default-sized one share a key")
	}
}

func TestEffectiveHotelProviderTimeout(t *testing.T) {
	t.Setenv("TRVL_PROVIDER_TIMEOUT", "")
	if got := effectiveHotelProviderTimeout(HotelSearchOptions{}); got != hotelAuxProviderTimeout {
		t.Fatalf("default = %v, want today's %v", got, hotelAuxProviderTimeout)
	}
	t.Setenv("TRVL_PROVIDER_TIMEOUT", "7s")
	if got := effectiveHotelProviderTimeout(HotelSearchOptions{}); got != 7*time.Second {
		t.Fatalf("env = %v, want 7s", got)
	}
	if got := effectiveHotelProviderTimeout(HotelSearchOptions{ProviderTimeout: 2 * time.Second}); got != 2*time.Second {
		t.Fatalf("option = %v, want 2s (option beats env)", got)
	}
}

func stubHotelSources(t *testing.T) (googleCalls, bookingCalls *atomic.Int32, releaseBooking chan struct{}) {
	t.Helper()
	origFetch, origBooking, origBreaker := fetchHotelPageFullFn, SearchBooking, hotelBreaker
	t.Cleanup(func() {
		fetchHotelPageFullFn, SearchBooking, hotelBreaker = origFetch, origBooking, origBreaker
	})
	hotelBreaker = breaker.NewWithConfig(1, time.Minute)
	googleCalls, bookingCalls = new(atomic.Int32), new(atomic.Int32)
	releaseBooking = make(chan struct{})
	t.Cleanup(func() { close(releaseBooking) })

	fetchHotelPageFullFn = func(_ context.Context, _ *batchexec.Client, _ string, _ HotelSearchOptions, _ int, _ string) (parseResult, error) {
		googleCalls.Add(1)
		return parseResult{Hotels: []models.HotelResult{{Name: "Google Rome Hotel", Price: 120, Currency: "EUR"}}}, nil
	}
	SearchBooking = func(ctx context.Context, _ string, _ HotelSearchOptions) ([]models.HotelResult, error) {
		bookingCalls.Add(1)
		select {
		case <-releaseBooking: // a slow provider
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return []models.HotelResult{{Name: "Booking Rome Hotel", Price: 90, Currency: "EUR"}}, nil
	}
	return googleCalls, bookingCalls, releaseBooking
}

func providerSearchOpts() HotelSearchOptions {
	return HotelSearchOptions{
		CheckIn: "2027-03-01", CheckOut: "2027-03-03", Currency: "EUR",
		MaxPages: 1, CenterLat: 41.9, CenterLon: 12.5,
	}
}

// AC3: one provider forced to time out; the other's results still come back
// and the slow one reports status timeout, within its own budget rather than
// the shared 10 s aux budget.
func TestSearchHotels_ProviderTimeoutKeepsTheOtherProvider(t *testing.T) {
	googleCalls, _, _ := stubHotelSources(t)
	opts := providerSearchOpts()
	opts.Providers = []string{"google_hotels", "booking"}
	opts.ProviderTimeout = 40 * time.Millisecond

	start := time.Now()
	res, err := SearchHotels(context.Background(), "Rome provider timeout", opts)
	if err != nil {
		t.Fatalf("SearchHotels: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("took %v; ProviderTimeout was not applied", elapsed)
	}
	if googleCalls.Load() == 0 || len(res.Hotels) != 1 || res.Hotels[0].Name != "Google Rome Hotel" {
		t.Fatalf("hotels = %+v, want only the google result", res.Hotels)
	}
	var booking *models.ProviderStatus
	for i := range res.ProviderStatuses {
		if res.ProviderStatuses[i].ID == "booking" {
			booking = &res.ProviderStatuses[i]
		}
	}
	if booking == nil || booking.Status != models.StatusTimeout {
		t.Fatalf("booking status = %+v, want timeout", booking)
	}
	// The caller's own short budget is not evidence the source is unhealthy.
	if hotelBreaker.Tripped("booking") {
		t.Fatal("a timeout against the caller's short budget tripped the shared breaker")
	}
}

// The Google Hotels primary fetch gets the same per-provider deadline as the
// auxiliary sources: a slow Google reports a timeout and never holds back the
// answer of a fast source.
func TestSearchHotels_SlowGoogleTimesOutAndOthersReturn(t *testing.T) {
	_, _, _ = stubHotelSources(t)
	fetchHotelPageFullFn = func(ctx context.Context, _ *batchexec.Client, _ string, _ HotelSearchOptions, _ int, _ string) (parseResult, error) {
		<-ctx.Done() // a Google that never answers within budget
		return parseResult{}, ctx.Err()
	}
	SearchBooking = func(_ context.Context, _ string, _ HotelSearchOptions) ([]models.HotelResult, error) {
		return []models.HotelResult{{Name: "Booking Rome Hotel", Price: 90, Currency: "EUR"}}, nil
	}
	opts := providerSearchOpts()
	opts.Providers = []string{"google_hotels", "booking"}
	opts.ProviderTimeout = 40 * time.Millisecond

	start := time.Now()
	res, err := SearchHotels(context.Background(), "Rome slow google", opts)
	if err != nil {
		t.Fatalf("SearchHotels: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("took %v; Google was not held to the provider timeout", elapsed)
	}
	if len(res.Hotels) != 1 || res.Hotels[0].Name != "Booking Rome Hotel" {
		t.Fatalf("hotels = %+v, want the booking result", res.Hotels)
	}
	var google *models.ProviderStatus
	for i := range res.ProviderStatuses {
		if res.ProviderStatuses[i].ID == "google_hotels" {
			google = &res.ProviderStatuses[i]
		}
	}
	if google == nil || google.Status != models.StatusTimeout {
		t.Fatalf("google status = %+v, want timeout", google)
	}
}

func TestSearchHotels_ProvidersRunOnlyTheNamedSources(t *testing.T) {
	t.Run("booking only skips google and the other aux sources", func(t *testing.T) {
		googleCalls, bookingCalls, _ := stubHotelSources(t)
		opts := providerSearchOpts()
		opts.Providers = []string{"booking"}
		opts.EnrichRooms = true // a provider selection skips room enrichment
		opts.ProviderTimeout = 40 * time.Millisecond
		res, err := SearchHotels(context.Background(), "Rome booking only", opts)
		if err != nil {
			t.Fatalf("SearchHotels: %v", err)
		}
		if googleCalls.Load() != 0 {
			t.Errorf("google fetched %d times, want 0", googleCalls.Load())
		}
		if bookingCalls.Load() != 1 {
			t.Errorf("booking called %d times, want 1", bookingCalls.Load())
		}
		for _, s := range res.ProviderStatuses {
			if s.ID != "booking" {
				t.Errorf("unexpected status for unrequested source %q", s.ID)
			}
		}
		if len(res.ProviderStatuses) != 1 {
			t.Errorf("statuses = %+v, want exactly the booking status", res.ProviderStatuses)
		}
	})
	t.Run("google only skips booking", func(t *testing.T) {
		googleCalls, bookingCalls, _ := stubHotelSources(t)
		opts := providerSearchOpts()
		opts.Providers = []string{"google_hotels"}
		res, err := SearchHotels(context.Background(), "Rome google only", opts)
		if err != nil {
			t.Fatalf("SearchHotels: %v", err)
		}
		if googleCalls.Load() == 0 || bookingCalls.Load() != 0 {
			t.Errorf("google=%d booking=%d, want google>0 booking=0", googleCalls.Load(), bookingCalls.Load())
		}
		if len(res.Hotels) != 1 {
			t.Errorf("hotels = %+v, want the google result", res.Hotels)
		}
	})
}

// TestSourcesNamedAreSourcesAsked: Anyplace gives trvl no listings, so it is not
// among the sources a search asks or the documents count.
func TestSourcesNamedAreSourcesAsked(t *testing.T) {
	for _, id := range append(hotelProviderIDs(), MarketedKeylessProviderNames()...) {
		if id == hotelAnyplaceID {
			t.Error("Anyplace is listed as a source, but no search can ask it")
		}
	}
	if n := len(MarketedKeylessProviderNames()); n != 12 {
		t.Errorf("%d keyless hotel sources; README, docs/PROVIDERS.md, docs/POSITIONING.md and docs/CLI.md say 12", n)
	}
}

// Old scripts that name Anyplace read that it is switched off, however often
// they ask; a search that does not name it never mentions it.
func TestSearchHotels_AnyplaceIsSwitchedOff(t *testing.T) {
	stubHotelSources(t)
	for name, tc := range map[string]struct {
		providers []string
		want      string
	}{
		"named":       {[]string{"google_hotels", "anyplace"}, models.StatusDisabled},
		"alone":       {[]string{"anyplace"}, models.StatusDisabled},
		"named again": {[]string{"anyplace", "google_hotels", "expedia"}, models.StatusDisabled},
		"not named":   {nil, ""},
	} {
		opts := providerSearchOpts()
		opts.CheckIn, opts.CheckOut = "2027-03-01", "2027-04-01"
		opts.Providers, opts.ProviderTimeout = tc.providers, 40*time.Millisecond
		res, err := SearchHotels(context.Background(), "Rome anyplace "+name, opts)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := ""
		for _, st := range res.ProviderStatuses {
			if st.ID == hotelAnyplaceID {
				got = st.Status
			}
		}
		if got != tc.want {
			t.Errorf("%s: Anyplace status = %q, want %q", name, got, tc.want)
		}
	}
}
