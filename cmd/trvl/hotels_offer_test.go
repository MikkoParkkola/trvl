package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/providers"
)

func offerTestRegistry(t *testing.T) *providers.Registry {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir) // Windows reads the home folder from here
	reg, err := providers.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// #912: on a terminal the first hotel search asks once; yes enables Airbnb in
// the same registry the search uses.
func TestOfferAirbnbInteractiveYesEnables(t *testing.T) {
	reg := offerTestRegistry(t)
	var out bytes.Buffer
	hint := offerAirbnb(reg, strings.NewReader("y\n"), &out, true)
	if hint != "" {
		t.Fatalf("interactive answer returned a hint: %q", hint)
	}
	if !reg.IsEnabled(providers.OfferedProvider) {
		t.Fatal("yes did not enable Airbnb")
	}
	for _, want := range []string{"www.airbnb.com", "robots.txt", "[y/N]"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("prompt missing %q:\n%s", want, out.String())
		}
	}
}

func TestOfferAirbnbInteractiveNoAsksOnlyOnce(t *testing.T) {
	reg := offerTestRegistry(t)
	var out bytes.Buffer
	offerAirbnb(reg, strings.NewReader("\n"), &out, true)
	if reg.IsEnabled(providers.OfferedProvider) {
		t.Fatal("Enter enabled Airbnb")
	}
	out.Reset()
	offerAirbnb(reg, strings.NewReader("y\n"), &out, true)
	if out.Len() != 0 || reg.IsEnabled(providers.OfferedProvider) {
		t.Fatalf("asked again after a no: %q", out.String())
	}
}

// Scripts and agents: never prompt, never block, never record an answer.
func TestOfferAirbnbNonInteractiveHintsOnly(t *testing.T) {
	reg := offerTestRegistry(t)
	var out bytes.Buffer
	hint := offerAirbnb(reg, strings.NewReader("y\n"), &out, false)
	if out.Len() != 0 {
		t.Fatalf("non-interactive run printed a prompt: %q", out.String())
	}
	if !strings.Contains(hint, "trvl providers enable airbnb") {
		t.Fatalf("hint = %q, want the enable command", hint)
	}
	if reg.IsEnabled(providers.OfferedProvider) || reg.PendingOffer() == nil {
		t.Fatal("non-interactive run recorded an answer")
	}
}

// Ctrl-D (no line read) is not an answer: the offer stays open. Neither is a
// line cut off before its newline.
func TestOfferAirbnbEOFIsNoAnswer(t *testing.T) {
	for _, input := range []string{"", "y"} {
		reg := offerTestRegistry(t)
		offerAirbnb(reg, strings.NewReader(input), &bytes.Buffer{}, true)
		if reg.PendingOffer() == nil || reg.IsEnabled(providers.OfferedProvider) {
			t.Fatalf("input %q recorded an answer", input)
		}
	}
}

// A capital Y with spaces still means yes.
func TestOfferAirbnbAnswerIsCaseInsensitive(t *testing.T) {
	reg := offerTestRegistry(t)
	offerAirbnb(reg, strings.NewReader("  Yes \n"), &bytes.Buffer{}, true)
	if !reg.IsEnabled(providers.OfferedProvider) {
		t.Fatal("' Yes ' was not taken as yes")
	}
}

// `trvl providers disable airbnb` answers the offer with no; enabling again
// afterwards still works.
func TestProvidersDisableThenEnableAirbnb(t *testing.T) {
	reg := offerTestRegistry(t)
	if err := reg.AnswerOffer(providers.OfferedProvider, true); err != nil {
		t.Fatal(err)
	}
	if err := runProvidersDisable(providers.OfferedProvider); err != nil {
		t.Fatal(err)
	}
	after, err := providers.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if after.IsEnabled(providers.OfferedProvider) || after.PendingOffer() != nil {
		t.Fatal("disable did not stop the offer")
	}
	if err := runProvidersEnable(providers.OfferedProvider, true); err != nil {
		t.Fatal(err)
	}
	again, err := providers.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if !again.IsEnabled(providers.OfferedProvider) {
		t.Fatal("re-enable after disable failed")
	}
}

func TestOfferAirbnbNilRegistry(t *testing.T) {
	if hint := offerAirbnb(nil, strings.NewReader("y\n"), &bytes.Buffer{}, true); hint != "" {
		t.Fatalf("nil registry hint = %q", hint)
	}
}
