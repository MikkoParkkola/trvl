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
	// With --current-price the currency belongs to a held booking.
	if flag == nil || flag.Changed || cmd.Flags().Lookup("current-price") != nil {
		return
	}
	prefs, err := preferences.Load()
	if err != nil || prefs.DisplayCurrency == preferences.Default().DisplayCurrency {
		return
	}
	_ = flag.Value.Set(prefs.DisplayCurrency) // a string flag takes any value
}
