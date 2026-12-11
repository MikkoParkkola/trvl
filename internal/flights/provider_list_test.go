package flights

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestParseProviderList(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    []string
		wantErr string
	}{
		{name: "empty means default", raw: "", want: nil},
		{name: "single value passes through for the solo switch", raw: "Skiplagged", want: []string{"skiplagged"}},
		{name: "list is canonical and trimmed", raw: " ryanair , Wizz ,af-klm", want: []string{"ryanair", "wizzair", "afklm"}},
		{name: "aliases collapse and duplicates drop", raw: "vy,vueling,dy", want: []string{"vueling", "norwegian"}},
		{name: "google in a list is rejected", raw: "ryanair,google", wantErr: "google and kiwi run together as the default search"},
		{name: "kiwi in a list is rejected", raw: "kiwi,skiplagged", wantErr: "google and kiwi run together as the default search"},
		{name: "unknown name lists the valid ones", raw: "ryanair,nope", wantErr: `unsupported provider "nope" (valid: `},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseProviderList(tt.raw)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want substring %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEffectiveProviderTimeout(t *testing.T) {
	t.Setenv("TRVL_PROVIDER_TIMEOUT", "")
	if got := EffectiveProviderTimeout(0); got != 20*time.Second {
		t.Fatalf("default = %v, want 20s (today's value)", got)
	}
	t.Setenv("TRVL_PROVIDER_TIMEOUT", "8s")
	if got := EffectiveProviderTimeout(0); got != 8*time.Second {
		t.Fatalf("env = %v, want 8s", got)
	}
	if got := EffectiveProviderTimeout(3 * time.Second); got != 3*time.Second {
		t.Fatalf("flag = %v, want 3s (flag beats env)", got)
	}
	t.Setenv("TRVL_PROVIDER_TIMEOUT", "garbage")
	if got := EffectiveProviderTimeout(0); got != 20*time.Second {
		t.Fatalf("bad env = %v, want the 20s default", got)
	}
}

// AC3: one provider forced to time out; the other's results still come back
// and the slow one reports status timeout.
func TestSearchProviders_SlowProviderTimesOutOthersReturn(t *testing.T) {
	orig := soloSearch
	t.Cleanup(func() { soloSearch = orig })

	var mu sync.Mutex
	var called []string
	soloSearch = func(ctx context.Context, name, origin, dest, date string, _ SearchOptions) (*models.FlightSearchResult, error) {
		mu.Lock()
		called = append(called, name)
		mu.Unlock()
		if name == "wizzair" {
			<-ctx.Done() // the slow provider
			return nil, ctx.Err()
		}
		return &models.FlightSearchResult{
			Success: true,
			Count:   1,
			Flights: []models.FlightResult{{Price: 49, Currency: "EUR"}},
			ProviderStatuses: []models.ProviderStatus{
				{ID: name, Name: name, Status: models.StatusOK, Results: 1},
			},
		}, nil
	}

	start := time.Now()
	res, err := SearchProviders(context.Background(), []string{"ryanair", "wizzair"}, "HEL", "BCN", "2027-03-01", SearchOptions{}, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("SearchProviders error = %v, want partial success", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("took %v; the per-provider timeout was not applied", elapsed)
	}
	if !res.Success || res.Count != 1 || len(res.Flights) != 1 {
		t.Fatalf("result = %+v, want the one ryanair flight", res)
	}
	status := map[string]string{}
	for _, s := range res.ProviderStatuses {
		status[s.ID] = s.Status
	}
	if status["ryanair"] != models.StatusOK {
		t.Errorf("ryanair status = %q, want ok", status["ryanair"])
	}
	if status["wizzair"] != models.StatusTimeout {
		t.Errorf("wizzair status = %q, want timeout", status["wizzair"])
	}
	if len(called) != 2 {
		t.Errorf("called %v, want exactly the two requested providers", called)
	}
}

func TestSearchProviders_AllFailReturnsAnErrorWithStatuses(t *testing.T) {
	orig := soloSearch
	t.Cleanup(func() { soloSearch = orig })
	soloSearch = func(ctx context.Context, name, _, _, _ string, _ SearchOptions) (*models.FlightSearchResult, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	res, err := SearchProviders(context.Background(), []string{"easyjet", "vueling"}, "HEL", "BCN", "2027-03-01", SearchOptions{}, 30*time.Millisecond)
	if err == nil {
		t.Fatal("want an error when every provider fails")
	}
	if res == nil || len(res.ProviderStatuses) != 2 {
		t.Fatalf("result = %+v, want both statuses kept for the report", res)
	}
}
