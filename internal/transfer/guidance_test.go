package transfer

import (
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/transfer/airportkb"
)

func TestAirportGuidanceIsMarkedOncePerAnswerAndOnlyWhenTheKBWasUsed(t *testing.T) {
	t.Parallel()
	routes := []models.GroundRoute{{Provider: "metro", Type: "train", Price: 5, Currency: "EUR", Duration: 30}}
	if got := BuildOptions(routes, "BCN", "a", "b").Guidance; got != airportkb.Guidance {
		t.Fatalf("KB-backed comparison Guidance = %q", got)
	}
	if got := BuildOptions(routes, "", "a", "b").Guidance; got != "" {
		t.Fatalf("no airport, no guidance; got %q", got)
	}
	sched := BuildSchedule(ScheduleInput{
		AirportCode: "BCN", International: true, GroundMinutes: 30, GroundMode: "train",
		DepartureLocal: time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC),
	})
	n := 0
	for _, a := range sched.Assumptions {
		if strings.Contains(a, airportkb.Guidance) {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("schedule assumptions carry the guidance %d times: %v", n, sched.Assumptions)
	}
}
