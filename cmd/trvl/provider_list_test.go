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
