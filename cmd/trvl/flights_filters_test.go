package main

import (
	"strings"
	"testing"
)

// A filter that cannot be read stops the search before any source is asked.
func TestFlightsRefusesUnreadableFilters(t *testing.T) {
	for want, args := range map[string][]string{
		`unknown alliance "MOONWORLD"`: {"--alliance", "moonworld"},
		"invalid --layover-at":         {"--layover-at", "frankfurt"},
		"is not a time window":         {"--depart", "morning"},
		"needs a return date":          {"--return-depart", "09:00-"},
	} {
		cmd := flightsCmd()
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		cmd.SetArgs(append([]string{"HEL", "JFK", "2027-03-16"}, args...))
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: err = %v, want %q", args, err, want)
		}
	}
}
