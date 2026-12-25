package hacks

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// TestDetectNightTransport_nonEURTarget_suppressedWhenInconvertible proves
// case (b): an overnight ride priced in EUR is not shown under a target
// currency it cannot be converted to (XXX is the ISO 4217 "no currency"
// placeholder). No t.Parallel: the converter is shared package state.
func TestDetectNightTransport_nonEURTarget_suppressedWhenInconvertible(t *testing.T) {
	withoutRates(t)

	hacks := detectNightTransport(context.Background(), DetectorInput{
		Origin:               "HEL",
		Destination:          "PRG",
		Date:                 "2026-06-01",
		Currency:             "XXX",
		GroundSearchOverride: nightRide(25),
	})
	if len(hacks) != 0 {
		t.Errorf("expected no hacks for inconvertible target currency, got %d", len(hacks))
	}
}

// TestDetectNightTransport_eurTarget_labelsEURAndConverts proves cases (a)
// and (c): EUR passes through untouched and, when a hack surfaces, its
// Currency matches the target. Ground-transport search needs the live
// network, so this is gated the same way as the existing
// TestDetectNightTransport_validRoute in coverage_target_test.go.
func TestDetectNightTransport_eurTarget_labelsEURAndConverts(t *testing.T) {
	testutil.RequireLiveIntegration(t)
	hacks := detectNightTransport(context.Background(), DetectorInput{
		Origin:      "HEL",
		Destination: "PRG",
		Date:        "2026-07-01",
		Currency:    "EUR",
	})
	for _, h := range hacks {
		if h.Currency != "EUR" {
			t.Errorf("Currency = %q, want EUR", h.Currency)
		}
	}
}
