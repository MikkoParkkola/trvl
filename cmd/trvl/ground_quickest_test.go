package main

import (
	"context"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/trip"
)

// Madrid to Barcelona opened with a 16-hour bus above the 3-hour trains, whose
// operator read "transitous" (seen live 2026-12-29).
func TestGroundTableNamesQuickestAndOperators(t *testing.T) {
	bus := models.GroundRoute{Provider: "flixbus", Type: "bus", Price: 63.23, Currency: "EUR", Duration: 970,
		Departure: models.GroundStop{Time: "2027-01-20T15:10:00+01:00"}, Arrival: models.GroundStop{Time: "2027-01-21T07:20:00+01:00"}}
	train := models.GroundRoute{Provider: "transitous", Type: "train", Duration: 189,
		Departure: models.GroundStop{Time: "2027-01-20T08:57:00+01:00"}, Arrival: models.GroundStop{Time: "2027-01-20T12:06:00+01:00"},
		Legs: []models.GroundLeg{{Provider: "RENFE OPERADORA"}, {Provider: "RENFE OPERADORA"}}}

	out := captureStdout(t, func() {
		err := printGroundTable(context.Background(), "", &models.GroundSearchResult{Success: true, Count: 2, Routes: []models.GroundRoute{bus, train}})
		if err != nil {
			t.Error(err)
		}
	})
	for _, want := range []string{"07:20 +1", "| RENFE OPERADORA |", "Quickest: train, 3h 9m, 08:57 to 12:06 with RENFE OPERADORA (trvl has no price for it)"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if got := quickestLine([]models.GroundRoute{train, bus}); got != "" {
		t.Errorf("the list opens with the quickest, yet it says %q", got)
	}
	back := train
	back.Direction = "inbound"
	if got := quickestLine([]models.GroundRoute{bus, back}); !strings.HasPrefix(got, "Quickest inbound: train") {
		t.Errorf("a return trip reads %q", got)
	}
	if got := quickestLine(nil); got != "" {
		t.Errorf("no routes: %q", got)
	}

	for want, legs := range map[string][]string{
		"transitous":    {"transitous", ""},
		"SNCF + SBB":    {"SNCF", "SBB"},
		"ATAC + 2 more": {"ATAC", "Trenitalia", "ATM"},
	} {
		r := models.GroundRoute{Provider: "transitous"}
		for _, l := range legs {
			r.Legs = append(r.Legs, models.GroundLeg{Provider: l})
		}
		if got := r.Operators(); got != want {
			t.Errorf("Operators() = %q, want %q", got, want)
		}
	}
}

func TestAirportTransferTableShowsTheNote(t *testing.T) {
	note := "trvl found no train or bus timetable for this trip."
	out := captureStdout(t, func() {
		err := printAirportTransferTable(context.Background(), "", &trip.AirportTransferResult{
			Success: true, Count: 1, Note: note, Routes: []models.GroundRoute{{Provider: "taxi", Type: "taxi", Price: 58, Currency: "EUR"}}})
		if err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, note) {
		t.Errorf("no note in:\n%s", out)
	}
}
