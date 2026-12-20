package flights

import "github.com/MikkoParkkola/trvl/internal/models"

// nativeWithReturns is the step that decides what a native round-trip fare
// shows for its return, given the inbound one-way options the composer
// already fetched. It returns the fares and the status rows to report.
func nativeWithReturns(native, inbound []models.FlightResult) ([]models.FlightResult, []models.ProviderStatus) {
	out, st := enrichNativeReturnLegs(native, inbound, roundTripNativeReturnCandidates)
	return out, []models.ProviderStatus{st}
}
