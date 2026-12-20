package flights

import "github.com/MikkoParkkola/trvl/internal/models"

// nativeWithReturns is the step that decides what a native round-trip fare
// shows for its return. A Google or Kiwi fare that came back for an outbound
// only is quoted as the starting round-trip total with that outbound; which
// return it pairs with, and at what price, is chosen at booking. Attaching a
// separately searched return to it would show a pair nobody priced together
// at another pair's price (MIK-11488, GitHub issue 1015), so the fare is
// returned as it is. Composed pairs (two one-way prices summed) and native
// fares that carry both legs already show their own pair's price.
func nativeWithReturns(native, _ []models.FlightResult) ([]models.FlightResult, []models.ProviderStatus) {
	return native, nil
}
