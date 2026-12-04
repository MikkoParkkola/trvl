package providers

import (
	"strings"
	"testing"
)

// #912: Airbnb is offered once on the first hotel search; the answer is the
// consent record in the existing state file, so it survives restarts.
func TestPendingOfferIsAirbnbUntilAnswered(t *testing.T) {
	root := t.TempDir()
	reg, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	offer := reg.PendingOffer()
	if offer == nil || offer.ID != OfferedProvider {
		t.Fatalf("fresh registry: PendingOffer = %v, want %s", offer, OfferedProvider)
	}

	if err := reg.AnswerOffer(OfferedProvider, false); err != nil {
		t.Fatal(err)
	}
	if reg.PendingOffer() != nil {
		t.Fatal("offer still pending after a no")
	}
	if reg.IsEnabled(OfferedProvider) {
		t.Fatal("a no enabled the provider")
	}

	reloaded, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.PendingOffer() != nil || reloaded.IsEnabled(OfferedProvider) {
		t.Fatal("the no did not survive a restart")
	}
	if c := reloaded.Get(OfferedProvider).Consent; c == nil || c.Granted {
		t.Fatalf("declined consent record = %+v, want granted=false", c)
	}
}

func TestAnswerOfferYesEnablesNow(t *testing.T) {
	root := t.TempDir()
	reg, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.AnswerOffer(OfferedProvider, true); err != nil {
		t.Fatal(err)
	}
	if !reg.IsEnabled(OfferedProvider) {
		t.Fatal("a yes did not enable the provider in the same registry")
	}
	if c := reg.Get(OfferedProvider).Consent; c == nil || !c.Granted || c.Domain != "www.airbnb.com" {
		t.Fatalf("consent = %+v, want granted for www.airbnb.com", c)
	}
	reloaded, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.IsEnabled(OfferedProvider) || reloaded.PendingOffer() != nil {
		t.Fatal("the yes did not survive a restart")
	}
}

// The CLI disable records a no after removing the provider (Delete, then
// AnswerOffer(false)); a bare Delete, as MCP remove_provider does, reopens the
// offer instead of answering it for the user.
func TestDisableThenDeclineStopsTheOffer(t *testing.T) {
	root := t.TempDir()
	reg, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.AnswerOffer(OfferedProvider, true); err != nil {
		t.Fatal(err)
	}
	if err := reg.Delete(OfferedProvider); err != nil {
		t.Fatal(err)
	}
	if reg.PendingOffer() == nil {
		t.Fatal("a bare Delete should reopen the offer, not answer it")
	}
	if err := reg.AnswerOffer(OfferedProvider, false); err != nil {
		t.Fatal(err)
	}
	reloaded, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.IsEnabled(OfferedProvider) || reloaded.PendingOffer() != nil {
		t.Fatal("disable plus decline did not stop the offer")
	}
}

// A long-lived process (the MCP server) sees an answer given in another
// process, and its own late answer never overwrites it.
func TestOfferSeesAnswersFromAnotherProcess(t *testing.T) {
	root := t.TempDir()
	server, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	terminal, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := terminal.AnswerOffer(OfferedProvider, true); err != nil {
		t.Fatal(err)
	}
	if server.PendingOffer() != nil {
		t.Fatal("server still offers after the user answered in a terminal")
	}
	if !server.IsEnabled(OfferedProvider) {
		t.Fatal("server did not pick up the terminal's yes")
	}
	if err := server.AnswerOffer(OfferedProvider, false); err != nil {
		t.Fatal(err)
	}
	again, err := newSourceRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	if !again.IsEnabled(OfferedProvider) {
		t.Fatal("a late no overwrote the user's yes")
	}
}

func TestAnswerOfferRejectsUnknownProvider(t *testing.T) {
	reg, err := newSourceRegistry(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.AnswerOffer("no-such-provider", true); err == nil {
		t.Fatal("AnswerOffer accepted an unknown provider")
	}
}

func TestConsentNoticeNamesDomainAndResponsibility(t *testing.T) {
	got := ConsentNotice("www.airbnb.com")
	for _, want := range []string{"www.airbnb.com", "robots.txt", "terms", "responsibility"} {
		if !strings.Contains(got, want) {
			t.Fatalf("ConsentNotice missing %q:\n%s", want, got)
		}
	}
}
