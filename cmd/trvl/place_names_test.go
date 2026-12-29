package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/destinations"
)

func TestPlaceArgs(t *testing.T) {
	var asked string
	old := geocodePlace
	t.Cleanup(func() { geocodePlace = old })
	geocodePlace = func(_ context.Context, name string) (destinations.GeoResult, error) {
		asked = name
		if name == "Nowhereville" {
			return destinations.GeoResult{}, errors.New("no such place")
		}
		return destinations.GeoResult{Lat: 41.9, Lon: 12.5, DisplayName: name}, nil
	}

	for _, tc := range []struct {
		args     []string
		asked    string // the name looked up; empty when none may be
		lat, lon float64
		wantErr  string
	}{
		{[]string{"Rome"}, "Rome", 41.9, 12.5, ""},
		{[]string{"New", "York"}, "New York", 41.9, 12.5, ""},
		{[]string{"Trastevere, Rome"}, "Trastevere, Rome", 41.9, 12.5, ""},
		{[]string{"10", "Downing", "Street"}, "10 Downing Street", 41.9, 12.5, ""},
		{[]string{"Route", "66"}, "Route 66", 41.9, 12.5, ""},
		{[]string{"41", "2"}, "", 41, 2, ""},
		{[]string{"Nan"}, "Nan", 41.9, 12.5, ""}, // a town in Thailand, not a number
		{[]string{"Nowhereville"}, "Nowhereville", 0, 0, `find "Nowhereville"`},
		{[]string{"41.38", "2.17"}, "", 41.38, 2.17, ""},
		{[]string{"28.7,-13.8"}, "", 28.7, -13.8, ""},
		{[]string{"41.38"}, "", 0, 0, "lat"},
		{[]string{"41.38", "east"}, "", 0, 0, "invalid longitude"},
		{nil, "", 0, 0, "name a place"},
		{[]string{" "}, "", 0, 0, "name a place"},
	} {
		asked = ""
		cmd := nearbyCmd()
		cmd.SetContext(context.Background())
		lat, lon, err := placeArgs(cmd, tc.args)
		if asked != tc.asked || lat != tc.lat || lon != tc.lon {
			t.Errorf("placeArgs(%q) = %v, %v, asked %q; want %v, %v, asked %q", tc.args, lat, lon, asked, tc.lat, tc.lon, tc.asked)
		}
		if (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("placeArgs(%q) error %v, want %q", tc.args, err, tc.wantErr)
		}
	}
}

func TestVisaTakesPlainArguments(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		wantErr string
	}{
		{[]string{"FI", "JP"}, ""},
		{[]string{"finland", "South Korea"}, ""},
		{[]string{"FI"}, "passport country, then the destination"},
		{[]string{"FI", "JP", "--passport", "US"}, "passport country, then the destination"},
		{[]string{"FI", "Atlantis"}, "unknown destination"},
		{nil, "give the passport country"},
	} {
		for _, as := range []string{"table", "json"} {
			visaRun(t, as, tc.args, tc.wantErr)
		}
	}
}

func visaRun(t *testing.T, as string, args []string, wantErr string) {
	t.Helper()
	old := format
	format = as
	defer func() { format = old }()
	cmd := visaCmd()
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetArgs(append([]string{}, args...))
	err := cmd.Execute()
	if (err == nil) != (wantErr == "") || err != nil && !strings.Contains(err.Error(), wantErr) {
		t.Errorf("visa %q as %s: error %v, want %q", args, as, err, wantErr)
	}
}
