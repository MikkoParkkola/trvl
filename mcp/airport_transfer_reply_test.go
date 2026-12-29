package mcp

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/trip"
)

func TestAirportTransferReplyNamesOperatorAndNote(t *testing.T) {
	result := &trip.AirportTransferResult{
		Success: true, Airport: "Rome Fiumicino", Destination: "Rome", Date: "2027-01-20", Count: 1, ExactMatches: 1,
		Note: "trvl found no train or bus timetable for this trip.",
		Routes: []models.GroundRoute{{Provider: "transitous", Type: "train", Duration: 32,
			Departure: models.GroundStop{Time: "2027-01-20T09:08:00+01:00"}, Arrival: models.GroundStop{Time: "2027-01-20T09:40:00+01:00"},
			Legs: []models.GroundLeg{{Provider: "TRENITALIA"}}}},
	}
	content, _, err := airportTransferReply(result)
	if err != nil || len(content) == 0 {
		t.Fatalf("no reply: %v", err)
	}
	for _, want := range []string{result.Note, "TRENITALIA 09:08"} {
		if !strings.Contains(content[0].Text, want) {
			t.Errorf("no %q in:\n%s", want, content[0].Text)
		}
	}
}
