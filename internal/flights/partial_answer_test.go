package flights

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11661: a search whose caller runs out of time answers with what the
// quick sources found and names the one that did not finish.
func TestASearchOutOfTimeKeepsWhatItFound(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	res, err := doFlightSearchSingleflight(ctx, "partial-answer", func(shared context.Context) (*models.FlightSearchResult, error) {
		out := runProviderTasks(shared, []providerTask{
			{name: "quick-source", run: func(context.Context) providerOutcome {
				return providerOutcome{
					flights: []models.FlightResult{{Price: 90, Currency: "EUR"}},
					status:  models.ProviderStatus{ID: "quick-source", Status: models.StatusOK},
				}
			}},
			{name: "hanging-source", run: func(ctx context.Context) providerOutcome {
				<-ctx.Done()
				time.Sleep(time.Second) // does not even notice the end
				return providerOutcome{}
			}},
		}, 2, perProviderTimeout)
		return &models.FlightSearchResult{
			Success: true, Flights: out[0].flights,
			ProviderStatuses: []models.ProviderStatus{out[0].status, out[1].status},
		}, nil
	})
	if err != nil || len(res.Flights) != 1 {
		t.Fatalf("result %+v, %v; want the fare of the quick source", res, err)
	}
	if st := res.ProviderStatuses[1]; st.ID != "hanging-source" || st.Status != models.StatusTimeout {
		t.Errorf("status %+v, want the hanging source named as out of time", st)
	}
}
