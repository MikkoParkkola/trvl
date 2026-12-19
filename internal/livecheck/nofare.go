package livecheck

import "github.com/MikkoParkkola/trvl/internal/models"

// noFareCheck decides what a flight search that produced no priced fare
// means. When every source that was asked answered, it is an honest "found
// nothing" and noFareCheck returns nil. When some source failed, the fare may
// sit with that source (MIK-11488: on the 2026-12-19 nightly Google and
// Skiplagged were refused and Kiwi had no HEL-LHR fare), so the check failed
// and a price watch must not record it. The failure is transient when every
// failed source was throttled, blocked or timed out, whatever the answering
// sources returned.
func noFareCheck(result *models.FlightSearchResult) error {
	if models.ComputeCompleteness(result.ProviderStatuses).MayClaimExhaustive() {
		return nil
	}
	lines := models.ProviderFailureLines(result.ProviderStatuses)
	if lines != "" {
		lines = "\n" + lines
	}
	return outage(failuresTransient(result.ProviderStatuses), "flight search found no fare and not every source answered%s", lines)
}
