package main

import (
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"

	"github.com/MikkoParkkola/trvl/internal/preferences"
)

// probeCurrency is what a command with the default preset reads after args.
func probeCurrency(t *testing.T, preset string, args ...string) (value string) {
	t.Helper()
	probe := &cobra.Command{Use: "probe"}
	probe.Flags().StringVar(&value, "currency", preset, "")
	if err := probe.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	useSavedCurrency(probe)
	return value
}

func TestSavedCurrencyFillsAnUntypedFlag(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	if got := probeCurrency(t, "EUR"); got != "EUR" {
		t.Errorf("without saved preferences: %q", got)
	}

	traveller := preferences.Default()
	traveller.DisplayCurrency = "USD"
	if err := preferences.SaveTo(filepath.Join(dir, ".trvl", "preferences.json"), traveller); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		preset string
		typed  []string
		want   string
	}{
		{"", nil, "USD"},
		{"EUR", nil, "USD"},
		{"", []string{"--currency=GBP"}, "GBP"},
	}
	for _, c := range cases {
		if got := probeCurrency(t, c.preset, c.typed...); got != c.want {
			t.Errorf("preset %q, typed %v: %q, want %q", c.preset, c.typed, got, c.want)
		}
	}
}
