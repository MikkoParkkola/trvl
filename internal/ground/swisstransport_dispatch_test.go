package ground

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Ground search launches swiss_transport for a pair with a Swiss station and
// reports it not served, without a request, for a pair with none.
func TestSearchByNameDispatchesSwissTransport(t *testing.T) {
	fixture := readSwissFixture(t)
	var calls atomic.Int32
	withSwissTransportServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write(fixture)
	}))
	opts := SearchOptions{Currency: "EUR", Providers: []string{"swiss_transport"}, NoCache: true}

	res, err := SearchByName(context.Background(), "Zurich", "Geneva", "2026-12-17", opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Routes) == 0 {
		t.Fatal("Zurich→Geneva: no swiss_transport routes")
	}
	before := calls.Load()
	if before == 0 {
		t.Fatal("Zurich→Geneva made no swiss_transport request")
	}

	res, err = SearchByName(context.Background(), "Oslo", "Bergen", "2026-12-17", opts)
	if err != nil {
		t.Fatal(err)
	}
	if after := calls.Load(); after != before {
		t.Errorf("Oslo→Bergen made %d swiss_transport requests, want 0", after-before)
	}
	found := false
	for _, st := range res.ProviderStatuses {
		if st.ID == "swiss_transport" {
			found = true
			if st.Status != models.StatusSkipped || st.Reason != models.ReasonRouteNotServed {
				t.Errorf("Oslo→Bergen swiss_transport = %s/%s, want skipped/route not served", st.Status, st.Reason)
			}
		}
	}
	if !found {
		t.Error("Oslo→Bergen: no swiss_transport status row")
	}
}
