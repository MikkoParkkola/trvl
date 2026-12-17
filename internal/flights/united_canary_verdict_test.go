package flights

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// The United canary's decision runs on fixtures here, with no network: a search that
// found nothing while a provider did not answer is a skip, never drift; only a
// complete search can prove an absence.
func TestUnitedCanaryVerdict(t *testing.T) {
	flight := models.FlightResult{Provider: "google_flights"}
	partial := models.Completeness{State: models.CompletenessPartial, Missing: []string{"google_flights", "skiplagged"}}
	blocked := models.Completeness{State: models.CompletenessBlocked, Missing: []string{"google_flights"}}
	complete := models.Completeness{State: models.CompletenessComplete}

	cases := []struct {
		name     string
		res      models.FlightSearchResult
		withUA   int
		want     canaryKind
		wantText string
	}{
		{"zero flights, partial: skip", models.FlightSearchResult{Success: true, Completeness: partial}, 0, canarySkip, "skiplagged"},
		{"zero flights, blocked: skip", models.FlightSearchResult{Success: true, Completeness: blocked}, 0, canarySkip, "google_flights"},
		{"zero flights, complete: fail", models.FlightSearchResult{Success: true, Completeness: complete}, 0, canaryFail, "no itineraries"},
		{"zero flights, unset state: skip", models.FlightSearchResult{Success: true}, 0, canarySkip, testutil.IncompleteSkipPhrase},
		{"flights without United, partial: skip", models.FlightSearchResult{Success: true, Flights: []models.FlightResult{flight}, Completeness: partial}, 0, canarySkip, "skiplagged"},
		{"flights without United, complete: fail", models.FlightSearchResult{Success: true, Flights: []models.FlightResult{flight}, Completeness: complete}, 0, canaryFail, "United"},
		{"flights without United, unset state: skip", models.FlightSearchResult{Success: true, Flights: []models.FlightResult{flight}}, 0, canarySkip, testutil.IncompleteSkipPhrase},
		{"United present: pass", models.FlightSearchResult{Success: true, Flights: []models.FlightResult{flight}, Completeness: partial}, 1, canaryPass, ""},
		{"unsuccessful, transient text: skip", models.FlightSearchResult{Error: "google refused: cooldown"}, 0, canarySkip, "transient"},
		{"unsuccessful, other text: fail", models.FlightSearchResult{Error: "unexpected flight data format"}, 0, canaryFail, "unsuccessful"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := unitedCanaryVerdict(&c.res, c.withUA)
			if got.kind != c.want {
				t.Fatalf("kind = %v (%q), want %v", got.kind, got.msg, c.want)
			}
			if !strings.Contains(got.msg, c.wantText) {
				t.Errorf("message %q lacks %q", got.msg, c.wantText)
			}
		})
	}
}
