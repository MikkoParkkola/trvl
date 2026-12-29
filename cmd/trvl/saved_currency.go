package main

import (
	"github.com/spf13/cobra"

	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// useSavedCurrency gives a command whose --currency was not typed the currency
// saved in the preferences. The preset euro is no choice: with it every command
// keeps its own default.
func useSavedCurrency(cmd *cobra.Command) {
	flag := cmd.Flags().Lookup("currency")
	// A typed --current-price is in the currency of the held booking.
	if flag == nil || flag.Changed || cmd.Flags().Changed("current-price") {
		return
	}
	prefs, err := preferences.Load()
	if err != nil || !prefs.CurrencyChosen && prefs.DisplayCurrency == preferences.Default().DisplayCurrency {
		return
	}
	_ = flag.Value.Set(prefs.DisplayCurrency) // a string flag takes any value
}
