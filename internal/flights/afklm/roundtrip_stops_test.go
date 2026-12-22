package afklm

import "testing"

// MIK-11488 RT.5: an AF-KLM round trip counts the stops of every bound, so a
// nonstop outbound with a one-stop return reads as one stop, not nonstop.
func TestMapRecommendationsStopsCountEveryBound(t *testing.T) {
	seg := func(from, to, dep, arr string) Segment {
		return Segment{Origin: SegmentPlace{Code: from}, Destination: SegmentPlace{Code: to},
			MarketingFlight:   MarketingFlight{Number: "1", Carrier: MarketingCarrier{Code: "KL"}},
			DepartureDateTime: dep, ArrivalDateTime: arr, Duration: 80}
	}
	resp := &AvailableOffersResponse{
		Recommendations: []Recommendation{{FlightProducts: []FlightProduct{{
			Price:       Price{DisplayPrice: 200, Currency: "EUR"},
			Connections: []PricingConnection{{ConnectionID: 0}, {ConnectionID: 0}},
		}}}},
		Connections: [][]BoundConnection{
			{{ID: 0, Duration: 140, Segments: []Segment{seg("AMS", "BCN", "2027-02-20T07:00:00", "2027-02-20T09:20:00")}}},
			{{ID: 0, Duration: 340, Segments: []Segment{
				seg("BCN", "CDG", "2027-02-27T10:00:00", "2027-02-27T12:00:00"),
				seg("CDG", "AMS", "2027-02-27T14:00:00", "2027-02-27T15:20:00"),
			}}},
		},
	}
	got := mapRecommendations(resp, "AMS", "BCN")
	if len(got) != 1 || got[0].Stops != 1 {
		t.Fatalf("got %+v, want one fare with 1 stop", got)
	}
}
