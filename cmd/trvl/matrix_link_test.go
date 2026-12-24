package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11550: on the terminal the ITA Matrix sentence shows only where trvl
// already prints a browser link: the Google row without fares.

const matrixTestURL = "https://matrix.itasoftware.com/flights?search=abc"

func matrixResult(missLink bool) *models.FlightSearchResult {
	res := &models.FlightSearchResult{
		Success:    true,
		MatrixURL:  matrixTestURL,
		MatrixNote: "Same search on ITA Matrix (opens in your browser; trvl sends nothing to it). Matrix shows published fares, and some of them cannot be booked there.",
		ProviderStatuses: []models.ProviderStatus{{
			ID: "google_flights", Name: "Google Flights", Status: models.StatusRateLimited,
			FixHint: "open this search in your browser: https://www.google.com/travel/flights", FixHintCode: models.FixHintGoogleRetryLink,
		}},
	}
	if !missLink {
		res.ProviderStatuses[0] = models.ProviderStatus{ID: "google_flights", Name: "Google Flights", Status: models.StatusOK, Results: 5}
	}
	return res
}

func TestMatrixNotePrintsOnceWithTheGoogleMiss(t *testing.T) {
	var out bytes.Buffer
	res := matrixResult(true)
	hintBefore := res.ProviderStatuses[0].FixHint
	printMatrixNote(&out, res)
	text := out.String()
	if strings.Count(text, matrixTestURL) != 1 || !strings.Contains(text, "ITA Matrix") {
		t.Fatalf("output = %q, want the sentence and the address once", text)
	}
	if res.ProviderStatuses[0].FixHint != hintBefore {
		t.Errorf("the stored hint was changed: %q", res.ProviderStatuses[0].FixHint)
	}
}

func TestMatrixNoteStaysQuietOtherwise(t *testing.T) {
	var out bytes.Buffer
	printMatrixNote(&out, matrixResult(false)) // Google gave fares: no link on the terminal
	noURL := matrixResult(true)
	noURL.MatrixURL, noURL.MatrixNote = "", ""
	printMatrixNote(&out, noURL)
	printMatrixNote(&out, nil)
	if out.Len() != 0 {
		t.Fatalf("output = %q, want nothing", out.String())
	}
}

func TestFlightsHelpMentionsTheMatrixLink(t *testing.T) {
	long := flightsCmd().Long
	for _, want := range []string{"ITA Matrix", "--format json"} {
		if !strings.Contains(long, want) {
			t.Errorf("flights help lacks %q", want)
		}
	}
}
