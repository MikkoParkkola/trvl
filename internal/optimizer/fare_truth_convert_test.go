package optimizer

import (
	"context"
	"testing"
)

// A replay uses a fixed rate of one dollar for a euro; a live rate would need
// the network. Versions before convertCurrency do without this file.
func init() {
	replayExtra = append(replayExtra, func(t *testing.T) {
		saved := convertCurrency
		t.Cleanup(func() { convertCurrency = saved })
		convertCurrency = func(_ context.Context, amount float64, _, to string) (float64, string) { return amount, to }
	})
}
