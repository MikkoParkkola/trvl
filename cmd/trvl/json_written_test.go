package main

import (
	"bytes"
	"errors"
	"testing"

	"github.com/spf13/cobra"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11568: a command that has already printed its own JSON and then fails
// must not be followed by a second JSON object (the generic error one). The
// returned error says so, so no global state is involved.

func jsonFormatCommand() *cobra.Command {
	c := &cobra.Command{Use: "flights"}
	c.Flags().String("format", "table", "")
	_ = c.Flags().Set("format", "json")
	return c
}

func TestErrorAfterOwnJSONGetsNoSecondObject(t *testing.T) {
	cause := errors.New("every provider refused")
	var generic bytes.Buffer

	reportFailureAsJSON(jsonFormatCommand(), afterOwnJSON(cause), &generic)
	if generic.Len() != 0 {
		t.Fatalf("a second JSON object followed the command's own: %q", generic.String())
	}

	// Only the marked error is skipped: an error nothing printed for still gets its object.
	reportFailureAsJSON(jsonFormatCommand(), cause, &generic)
	if generic.Len() == 0 {
		t.Fatal("a plain error must still produce the JSON error object")
	}
}

func TestAfterOwnJSONKeepsTheError(t *testing.T) {
	cause := errors.New("every provider refused")
	wrapped := afterOwnJSON(cause)
	if !errors.Is(wrapped, cause) {
		t.Error("errors.Is must still find the cause")
	}
	if wrapped.Error() != cause.Error() {
		t.Errorf("the message changed: %q", wrapped.Error())
	}
	if afterOwnJSON(nil) != nil {
		t.Error("no error stays no error")
	}
}

func TestFlightFailureMarksOnlyWhatItPrinted(t *testing.T) {
	cause := errors.New("all flight providers failed")
	result := &models.FlightSearchResult{Error: cause.Error()}

	var printed bytes.Buffer
	err := reportFlightFailure(&printed, "json", result, cause)
	if printed.Len() == 0 {
		t.Fatal("the JSON result was not printed")
	}
	var generic bytes.Buffer
	reportFailureAsJSON(jsonFormatCommand(), err, &generic)
	if generic.Len() != 0 {
		t.Errorf("flights wrote its JSON and then the generic object too: %q", generic.String())
	}

	// Nothing printed for the table format, so the error stays plain.
	var tableOut bytes.Buffer
	plain := reportFlightFailure(&tableOut, "table", result, cause)
	reportFailureAsJSON(jsonFormatCommand(), plain, &generic)
	if generic.Len() == 0 {
		t.Error("with no JSON printed, the generic object must still appear")
	}
}
