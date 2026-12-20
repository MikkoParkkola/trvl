package flights

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// MIK-11488 row 1.3 (GitHub issue 1015): for MEL-LST, 2 adults, Google priced
// JQ733 out / JQ738 back at A$453 and JQ733 out / QF2096 back at A$779. A
// native round-trip quote for an outbound must never be shown with a return
// flight it was not priced with.

func pairLeg(code, num, from, to, departs string) models.FlightLeg {
	return models.FlightLeg{
		DepartureAirport: models.AirportInfo{Code: from},
		ArrivalAirport:   models.AirportInfo{Code: to},
		DepartureTime:    departs,
		AirlineCode:      code,
		FlightNumber:     num,
	}
}

func outboundQuote(num, departs string, price float64) models.FlightResult {
	return models.FlightResult{Price: price, Currency: "AUD", Provider: "Google Flights",
		Legs: []models.FlightLeg{pairLeg("JQ", num, "MEL", "LST", departs)}}
}

func returnOneWays() []models.FlightResult {
	return []models.FlightResult{
		{Price: 210, Currency: "AUD", Provider: "Google Flights", Legs: []models.FlightLeg{pairLeg("JQ", "738", "LST", "MEL", "2027-04-11T09:00")}},
		{Price: 540, Currency: "AUD", Provider: "Google Flights", Legs: []models.FlightLeg{pairLeg("QF", "2096", "LST", "MEL", "2027-04-11T17:00")}},
	}
}

func TestNativeQuoteShowsNoUnpricedReturn(t *testing.T) {
	raw := []models.FlightResult{outboundQuote("733", "2027-04-08T06:00", 453), outboundQuote("733", "2027-04-08T06:00", 470)}
	for name, shells := range map[string][]models.FlightResult{
		"Google": tagGoogleNativeRoundTrip(raw, "MEL", "LST", "2027-04-08", "2027-04-11", "AUD"),
		"Kiwi":   tagNativeRoundTrip(raw, kiwiNativeRoundTripWarning, "", "2027-04-08", "2027-04-11"),
	} {
		got, _ := nativeWithReturns(shells, returnOneWays())
		if len(got) != len(shells) {
			t.Fatalf("%s: %d quotes in, %d out; a quote must not be dropped", name, len(shells), len(got))
		}
		for i, f := range got {
			if flightHasInboundLeg(f) {
				t.Errorf("%s quote %d at %.0f %s shows return %s%s it was not priced with", name, i, f.Price, f.Currency, f.Legs[len(f.Legs)-1].AirlineCode, f.Legs[len(f.Legs)-1].FlightNumber)
			}
			if f.Price != shells[i].Price || len(f.Legs) != 1 || f.Legs[0].FlightNumber != "733" {
				t.Errorf("%s quote %d changed: price %.0f, %d legs", name, i, f.Price, len(f.Legs))
			}
			if f.FareType == models.FareRoundTrip {
				t.Errorf("%s quote %d is marked a priced round trip without a priced return", name, i)
			}
			if !strings.Contains(strings.Join(f.Warnings, " "), "at booking") {
				t.Errorf("%s quote %d lost the note that the return is chosen at booking: %q", name, i, f.Warnings)
			}
		}
	}
}

// An outbound that connects overnight, with its second flight departing on
// the return date, is still the outbound: the trip never comes back to MEL.
func TestOvernightOutboundIsNotTheReturn(t *testing.T) {
	legs := []models.FlightLeg{
		pairLeg("JQ", "501", "MEL", "SYD", "2027-04-08T22:00"),
		pairLeg("JQ", "733", "SYD", "LST", "2027-04-09T07:00"),
	}
	if _, hasInbound := directionTaggedLegs(legs, "2027-04-08", "2027-04-09"); hasInbound {
		t.Fatal("an overnight outbound connection was tagged as the return")
	}
	// Control: a real round trip that comes back to MEL keeps its return.
	rt := []models.FlightLeg{
		pairLeg("JQ", "733", "MEL", "LST", "2027-04-08T06:00"),
		pairLeg("JQ", "738", "LST", "MEL", "2027-04-11T09:00"),
	}
	if tagged, hasInbound := directionTaggedLegs(rt, "2027-04-08", "2027-04-11"); !hasInbound || tagged[1].Direction != "inbound" {
		t.Fatalf("a real return leg lost its direction: %+v", tagged)
	}
}

// Control: native fares that come back with both legs and their own price
// (Skiplagged, AFKLM) pass through unchanged.
func TestTwoLegNativeFaresUnchanged(t *testing.T) {
	for _, provider := range []string{"Skiplagged", "AFKLM"} {
		out := pairLeg("JQ", "733", "MEL", "LST", "2027-04-08T06:00")
		back := pairLeg("JQ", "738", "LST", "MEL", "2027-04-11T09:00")
		out.Direction, back.Direction = "outbound", "inbound"
		fare := models.FlightResult{Price: 453, Currency: "AUD", Provider: provider, FareType: models.FareRoundTrip, Legs: []models.FlightLeg{out, back}}
		got, _ := nativeWithReturns([]models.FlightResult{fare}, returnOneWays())
		if len(got) != 1 || got[0].Price != 453 || got[0].FareType != models.FareRoundTrip || len(got[0].Legs) != 2 || got[0].Legs[1].FlightNumber != "738" {
			t.Fatalf("%s two-leg fare changed: %+v", provider, got)
		}
	}
}
