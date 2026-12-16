package ground

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// TestLiveProbe_FlixBusStationCoordinates runs a real Berlin to Prague FlixBus
// search and checks, in order, that the stations autocomplete answers (status,
// decoding), that it lists stations whose ids the search used, and that those
// stops then carry coordinates (MIK-11195 AC2). A failure names the first step
// that broke, so a timeout or a changed id format is not read as "no coordinates".
// If the answer's shape differs from the synthetic fixtures in
// flixbus_station_coords_test.go, record the live answer and fix them.
func TestLiveProbe_FlixBusStationCoordinates(t *testing.T) {
	testutil.RequireLiveProbe(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	cityID := func(name string) string {
		cities, err := FlixBusAutoComplete(ctx, name)
		testutil.SkipIfTransient(t, err)
		if err != nil || len(cities) == 0 {
			t.Fatalf("autocomplete %q: %d cities, err %v", name, len(cities), err)
		}
		return cities[0].ID
	}
	day := time.Now().AddDate(0, 0, 14).Format("2006-01-02")
	routes, err := SearchFlixBus(ctx, cityID("Berlin"), cityID("Prague"), day, SearchOptions{})
	testutil.SkipIfTransient(t, err)
	if err != nil {
		t.Fatalf("search: %v", err)
	}

	stopIDs, cityNames, pointed := map[string]bool{}, map[string]bool{}, 0
	forEachStop(routes, func(s *models.GroundStop) {
		if s.ID == "" {
			return
		}
		stopIDs[s.ID] = true
		if s.City != "" {
			cityNames[s.City] = true
		}
		if s.Lat != nil && s.Lon != nil {
			pointed++
		}
	})
	if len(stopIDs) == 0 {
		t.Skipf("no station ids in %d routes Berlin to Prague on %s", len(routes), day)
	}

	listed, overlap := 0, 0
	for city := range cityNames {
		items, err := flixbusStationsFor(ctx, city)
		testutil.SkipIfTransient(t, err)
		if err != nil {
			t.Fatalf("stations lookup for %q failed (request or decoding): %v", city, err)
		}
		listed += len(items)
		for _, it := range items {
			if stopIDs[flixbusStationID(it.ID)] {
				overlap++
			}
		}
	}
	t.Logf("%d routes, %d station ids, %d stations listed, %d match a stop id, %d stops with coordinates", len(routes), len(stopIDs), listed, overlap, pointed)
	if listed == 0 {
		t.Fatal("the stations autocomplete answered with an empty list for every city")
	}
	if overlap == 0 {
		t.Fatal("no listed station has an id the search used: the id formats differ")
	}
	if pointed == 0 {
		t.Error("stations with matching ids are listed, but no stop got coordinates: they may lack a location in the answer")
	}
}
