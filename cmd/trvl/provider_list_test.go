package main

import (
	"strings"
	"testing"
)

// MIK-11192: --provider (comma list) and --provider-timeout exist on both
// the flights and the hotels command.
func TestProviderListFlagsExist(t *testing.T) {
	flightsFlags := flightsCmd().Flags()
	hotelsFlags := hotelsCmd().Flags()
	for _, f := range []string{"provider", "provider-timeout"} {
		if flightsFlags.Lookup(f) == nil {
			t.Errorf("flights is missing --%s", f)
		}
		if hotelsFlags.Lookup(f) == nil {
			t.Errorf("hotels is missing --%s", f)
		}
	}
}

func TestFlightsCmd_ProviderListRejectsGoogleInAList(t *testing.T) {
	cmd := flightsCmd()
	cmd.SetArgs([]string{"HEL", "BCN", "2027-03-01", "--provider", "ryanair,google"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "google and kiwi run together as the default search") {
		t.Fatalf("err = %v, want the google/kiwi-in-a-list refusal", err)
	}
}

func TestFlightsCmd_ProviderRefusals(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"delimiter only", []string{"--provider", ","}, "empty --provider list"},
		{"with award", []string{"--provider", "ryanair", "--award"}, "cannot be combined with --award or --compare-cabins"},
		{"with compare cabins", []string{"--provider", "ryanair,wizzair", "--compare-cabins"}, "cannot be combined with --award or --compare-cabins"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := flightsCmd()
			cmd.SetArgs(append([]string{"HEL", "BCN", "2027-03-01"}, tt.args...))
			if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want substring %q", err, tt.want)
			}
		})
	}
}

func TestProviderTimeoutNegativeIsRefused(t *testing.T) {
	flightsC := flightsCmd()
	flightsC.SetArgs([]string{"HEL", "BCN", "2027-03-01", "--provider-timeout", "-5s"})
	if err := flightsC.Execute(); err == nil || !strings.Contains(err.Error(), "must not be negative") {
		t.Fatalf("flights err = %v, want the negative-timeout refusal", err)
	}
	hotelsC := hotelsCmd()
	hotelsC.SetArgs([]string{"Rome", "--checkin", "2027-03-01", "--checkout", "2027-03-03", "--provider-timeout", "-5s"})
	if err := hotelsC.Execute(); err == nil || !strings.Contains(err.Error(), "must not be negative") {
		t.Fatalf("hotels err = %v, want the negative-timeout refusal", err)
	}
}

func TestHotelsCmd_ProviderListRejectsUnknownSource(t *testing.T) {
	cmd := hotelsCmd()
	cmd.SetArgs([]string{"Rome", "--checkin", "2027-03-01", "--checkout", "2027-03-03", "--provider", "booking,nope"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), `unsupported provider "nope"`) {
		t.Fatalf("err = %v, want the unknown-source refusal", err)
	}
}
