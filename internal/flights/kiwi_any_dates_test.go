package flights

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
)

// kiwiReturn sells AMS to LIS on one day and back on another.
func kiwiReturn(price int, out, back string) string {
	way := func(from, to, day string) string {
		return fmt.Sprintf(`{"from":%q,"to":%q,"departureTime":"%[3]sT10:00:00","arrivalTime":"%[3]sT13:00:00","segments":[{"from":%[1]q,"to":%[2]q,"departureTime":"%[3]sT10:00:00","arrivalTime":"%[3]sT13:00:00","carrier":"TP","flightNumber":"1"}]}`, from, to, day)
	}
	return fmt.Sprintf(`{"id":"x","price":%d,"outbound":%s,"inbound":%s}`, price, way("AMS", "LIS", out), way("LIS", "AMS", back))
}

func anyDates(ctx context.Context) ([]models.FlightResult, error) {
	return SearchKiwiAnyDates(ctx, []string{"AMS", "EIN"}, []string{"LIS"}, "2027-02-10", "2027-02-15", 3, SearchOptions{Adults: 2, Currency: "EUR"})
}

func TestSearchKiwiAnyDates(t *testing.T) {
	reply := kiwiReply(kiwiReturn(90, "2027-02-08", "2027-02-17"), kiwiReturn(50, "2027-02-12", "2027-02-12"))
	k := serveKiwiWeeks(t, func(_ context.Context, _ time.Time, _, adults int) (string, int) {
		if adults != 2 {
			t.Errorf("asked for %d travellers, want 2", adults)
		}
		return reply, http.StatusOK
	})
	got, err := anyDates(WithDateSweep(t.Context()))
	if err != nil || len(got) != 1 || got[0].Price != 90 {
		t.Fatalf("got %+v, %v; want the 90 only: the other return leaves before the landing", got, err)
	}
	if len(k.asked) != 1 || k.asked[0] != "2027-02-10 +-3" {
		t.Errorf("asked %v, want one request for the 10th, three days either side", k.asked)
	}
	if want := "AMS,EIN-LIS back 15/02/2027 +-3 on one ticket"; k.trip != want {
		t.Errorf("asked %q, want %q", k.trip, want)
	}

	reply = strings.Replace(reply, `"EUR"`, `"USD"`, 1)
	if got, err = anyDates(WithDateSweep(t.Context())); err != nil || len(got) != 0 {
		t.Errorf("got %+v, %v; want no fare in another currency", got, err)
	}
}

// One hour to change is enough on one ticket.
func TestSearchKiwiAnyDates_KeepsAShortChangeOnOneTicket(t *testing.T) {
	seg := `{"from":%q,"to":%q,"departureTime":"2027-02-10T%s:00","arrivalTime":"2027-02-10T%s:00","carrier":"LH","flightNumber":"1"}`
	trip := fmt.Sprintf(`{"id":"x","price":80,"outbound":{"from":"AMS","to":"LIS","departureTime":"2027-02-10T08:00:00","arrivalTime":"2027-02-10T13:00:00","segments":[`+seg+`,`+seg+`]}}`,
		"AMS", "FRA", "08:00", "09:00", "FRA", "LIS", "10:00", "13:00")
	k := serveKiwiWeeks(t, func(context.Context, time.Time, int, int) (string, int) { return kiwiReply(trip), http.StatusOK })
	got, err := SearchKiwiAnyDates(WithDateSweep(t.Context()), []string{"AMS"}, []string{"LIS"}, "2027-02-10", "", 3, SearchOptions{Currency: "EUR"})
	if err != nil || len(got) != 1 || got[0].SelfConnect || len(got[0].Warnings) != 0 || !strings.HasSuffix(k.trip, " on one ticket") {
		t.Errorf("got %+v, %v; want the trip, without a warning about separate tickets", got, err)
	}
}

func TestSearchKiwiAnyDates_StopsAfterARefusal(t *testing.T) {
	k := serveKiwiWeeks(t, func(context.Context, time.Time, int, int) (string, int) {
		return "", http.StatusTooManyRequests
	})
	ctx := WithDateSweep(t.Context())
	if _, err := anyDates(ctx); err == nil {
		t.Fatal("a refusal must come back as an error")
	}
	asked := len(k.asked)
	if got, _ := anyDates(ctx); len(got) != 0 || len(k.asked) != asked {
		t.Errorf("Kiwi was asked again after it refused: %v", k.asked)
	}

	k = serveKiwiWeeks(t, func(context.Context, time.Time, int, int) (string, int) { return kiwiNone, http.StatusOK })
	for range breaker.DefaultThreshold {
		flightBreaker.RecordFailure("kiwi")
	}
	if _, err := anyDates(WithDateSweep(t.Context())); err != nil || len(k.asked) != 0 {
		t.Errorf("a broken Kiwi was asked: %v, %v", k.asked, err)
	}
}

func TestMakeable(t *testing.T) {
	leg := func(way, from, to, leaves, lands string) models.FlightLeg {
		return models.FlightLeg{Direction: way, DepartureAirport: models.AirportInfo{Code: from}, ArrivalAirport: models.AirportInfo{Code: to},
			DepartureTime: leaves, ArrivalTime: lands}
	}
	change := func(leaves string, self bool) models.FlightResult {
		return models.FlightResult{SelfConnect: self, Stops: 1, Legs: []models.FlightLeg{
			leg("outbound", "HEL", "RIX", "2027-02-10T11:00", "2027-02-10T12:00"), leg("outbound", "RIX", "BCN", leaves, "2027-02-10T19:00")}}
	}
	across := func(leaves string) models.FlightResult {
		f := change(leaves, false)
		f.Legs[0].ArrivalAirport.Code, f.Legs[1].DepartureAirport.Code = "LHR", "LGW"
		return f
	}
	back := func(lands, from, leaves string) models.FlightResult {
		return models.FlightResult{Legs: []models.FlightLeg{
			leg("outbound", "HEL", "GRO", "2027-02-10T09:00", lands), leg("inbound", from, "HEL", leaves, "2027-02-11T23:00")}}
	}
	for name, c := range map[string]struct {
		f    models.FlightResult
		want bool
	}{
		"separate tickets, 50 minutes":          {change("2027-02-10T12:50", true), false},
		"separate tickets, 3 hours":             {change("2027-02-10T15:00", true), true},
		"one ticket, 50 minutes":                {change("2027-02-10T12:50", false), true},
		"one ticket, another airport, 1 hour":   {across("2027-02-10T13:00"), false},
		"one ticket, another airport, 3 hours":  {across("2027-02-10T15:00"), true},
		"leaves before it lands":                {change("2027-02-10T11:50", false), false},
		"leaves as it lands, separate tickets":  {change("2027-02-10T12:00", true), false},
		"no flights":                            {models.FlightResult{}, false},
		"landing time unknown":                  {back("", "GRO", "2027-02-11T10:00"), false},
		"back from there the same evening":      {back("2027-02-10T13:00", "GRO", "2027-02-10T19:00"), true},
		"back from there ten minutes later":     {back("2027-02-10T13:00", "GRO", "2027-02-10T13:10"), false},
		"back from elsewhere ten minutes later": {back("2027-02-10T13:00", "BCN", "2027-02-10T13:10"), false},
		"back from elsewhere the same evening":  {back("2027-02-10T13:00", "BCN", "2027-02-10T19:00"), false},
		"back from elsewhere the next day":      {back("2027-02-10T13:00", "BCN", "2027-02-11T10:00"), true},
	} {
		if got := makeable(c.f); got != c.want {
			t.Errorf("%s: makeable %v, want %v", name, got, c.want)
		}
	}
}
