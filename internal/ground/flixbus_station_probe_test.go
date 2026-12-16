package ground

import (
	"context"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/testutil"
)

// TestLiveProbe_FlixBusStationCoordinates runs a real Berlin to Prague FlixBus
// search and checks that stations the search names come back with coordinates
// from the stations autocomplete (MIK-11195 AC2). If it fails with ids but no
// coordinates, the stations answer differs from the synthetic fixture in
// flixbus_station_coords_test.go: record the live answer and fix the fixture.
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
	if len(routes) == 0 {
		t.Skip("no FlixBus routes Berlin to Prague on " + day)
	}

	withID, withPoint := 0, 0
	for _, r := range routes {
		for _, stop := range []models.GroundStop{r.Departure, r.Arrival} {
			if stop.ID != "" {
				withID++
			}
			if stop.Lat != nil && stop.Lon != nil {
				withPoint++
			}
		}
	}
	t.Logf("%d routes: %d stops with a station id, %d with coordinates", len(routes), withID, withPoint)
	if withID == 0 {
		t.Skip("the search answer carried no station ids")
	}
	if withPoint == 0 {
		t.Error("stops carry station ids but none has coordinates: the stations autocomplete answer no longer matches the lookup")
	}
}
