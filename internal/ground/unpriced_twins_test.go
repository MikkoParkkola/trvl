package ground

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestDropUnpricedTwins(t *testing.T) {
	row := func(provider, station, dep string, price float64, transfers int) models.GroundRoute {
		return models.GroundRoute{
			Provider: provider, Type: "train", Price: price, Transfers: transfers,
			Departure: models.GroundStop{City: "Berlin", Station: station, Time: dep},
			Arrival:   models.GroundStop{City: "Munich", Station: "München Hbf", Time: "2027-02-10T11:39:00+01:00"},
		}
	}
	const at0736, at0755 = "2027-02-10T07:36:00+01:00", "2027-02-10T07:55:00+01:00"
	got := dropUnpricedTwins([]models.GroundRoute{
		row("transitous", "S+U Berlin Hauptbahnhof", at0736, 0, 0),
		row("db", "Berlin Hbf", at0736, 39.99, 0),
		row("transitous", "one change", at0736, 0, 1),
		row("transitous", "another train", at0755, 0, 0),
		row("transitous", "an hour earlier, when the clocks change", "2027-02-10T07:36:00+02:00", 0, 0),
		row("transitous", "no time", "", 0, 0),
	})
	var stations []string
	for _, r := range got {
		stations = append(stations, r.Departure.Station)
	}
	want := []string{"Berlin Hbf", "one change", "another train", "an hour earlier, when the clocks change", "no time"}
	if len(stations) != len(want) {
		t.Fatalf("kept %q, want %q", stations, want)
	}
	for i := range want {
		if stations[i] != want[i] {
			t.Fatalf("kept %q, want %q", stations, want)
		}
	}
}
