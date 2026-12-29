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
	probe.Flags().Float64("current-price", 0, "")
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
		{"", []string{"--current-price=90"}, ""}, // the held booking has its own
	}
	for _, c := range cases {
		if got := probeCurrency(t, c.preset, c.typed...); got != c.want {
			t.Errorf("preset %q, typed %v: %q, want %q", c.preset, c.typed, got, c.want)
		}
	}
}

func TestAChosenEuroStays(t *testing.T) {
	p := preferences.Default()
	for _, set := range [][2]string{{"currency", "EUR"}, {"home_airports", "JFK"}} {
		if err := applyPreference(p, set[0], set[1]); err != nil {
			t.Fatal(err)
		}
	}
	if p.DisplayCurrency != "EUR" {
		t.Errorf("the first home changed a chosen EUR to %s", p.DisplayCurrency)
	}

	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	if err := preferences.SaveTo(filepath.Join(dir, ".trvl", "preferences.json"), p); err != nil {
		t.Fatal(err)
	}
	if got := probeCurrency(t, "USD"); got != "EUR" {
		t.Errorf("a chosen EUR gave %q", got)
	}
}
