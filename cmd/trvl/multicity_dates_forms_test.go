package main

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/trip"
)

// `trvl multi-city --dates` takes the departure date, and the return date if
// there is one, either as one "start,end" value or as the flag given twice; a
// departure alone prices the flight home on it, as before. No departure, or
// three or more dates, is refused before any search (MIK-11523: the gateway
// passes one value per argument, so its capability file repeats the flag).
func TestMultiCityDatesForms(t *testing.T) {
	before := optimizeMultiCity
	t.Cleanup(func() { optimizeMultiCity = before })

	cases := []struct {
		name       string
		dates      []string // the --dates values, one flag each
		depart     string
		ret        string
		wantRefuse bool
	}{
		{"one start,end value", []string{"2027-07-01,2027-07-21"}, "2027-07-01", "2027-07-21", false},
		{"the flag twice", []string{"2027-07-01", "2027-07-21"}, "2027-07-01", "2027-07-21", false},
		{"departure only", []string{"2027-07-01"}, "2027-07-01", "", false},
		{"departure and a trailing comma", []string{"2027-07-01,"}, "2027-07-01", "", false},
		{"blank departure", []string{",2027-07-21"}, "", "", true},
		{"blank departure, flag twice", []string{"", "2027-07-21"}, "", "", true},
		{"three dates", []string{"2027-07-01,2027-07-10,2027-07-21"}, "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got trip.MultiCityOptions
			called := false
			optimizeMultiCity = func(_ context.Context, _ string, _ []string, o trip.MultiCityOptions) (*trip.MultiCityResult, error) {
				called, got = true, o
				return &trip.MultiCityResult{}, nil
			}
			args := []string{"HEL", "--visit", "BCN", "--format", "json"}
			for _, d := range tc.dates {
				args = append(args, "--dates", d)
			}
			cmd := multiCityCmd()
			cmd.SetArgs(args)
			cmd.SilenceUsage, cmd.SilenceErrors = true, true
			err := cmd.Execute()
			if tc.wantRefuse {
				if err == nil || called || !strings.Contains(err.Error(), "--dates") {
					t.Fatalf("err = %v, searched = %v; want --dates refused before any search", err, called)
				}
				return
			}
			if err != nil || !called {
				t.Fatalf("err = %v, searched = %v; want the search to run", err, called)
			}
			if got.DepartDate != tc.depart || got.ReturnDate != tc.ret {
				t.Errorf("dates passed on: %q and %q, want %q and %q", got.DepartDate, got.ReturnDate, tc.depart, tc.ret)
			}
		})
	}
}

// --nights reaches the search, in the order of --visit.
func TestMultiCityNightsFlag(t *testing.T) {
	saved := optimizeMultiCity
	t.Cleanup(func() { optimizeMultiCity = saved })
	var got []int
	optimizeMultiCity = func(_ context.Context, _ string, _ []string, o trip.MultiCityOptions) (*trip.MultiCityResult, error) {
		got = o.Nights
		return &trip.MultiCityResult{}, nil
	}
	cmd := multiCityCmd()
	cmd.SetArgs([]string{"HEL", "--visit", "BCN,ROM", "--dates", "2027-07-01", "--nights", "4,3", "--format", "json"})
	if err := cmd.Execute(); err != nil || !slices.Equal(got, []int{4, 3}) {
		t.Errorf("nights %v, %v, want 4 and 3", got, err)
	}
}
