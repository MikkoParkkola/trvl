package ground

import (
	"context"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestPickCity(t *testing.T) {
	hits := []FlixBusCity{
		{ID: "a", Name: "Paris Beauvais", Country: "FR"},
		{ID: "b", Name: "Paris", Country: "US"},
		{ID: "c", Name: "paris", Country: "FR"},
	}
	cases := []struct {
		name, query string
		cities      []FlixBusCity
		want        string
	}{
		{"exact name beats first hit", "Paris", hits, "b"},
		{"requested country beats first exact", "Paris, fr", hits, "c"},
		{"no exact name falls back to first hit", "Pari", hits, "a"},
		{"unknown country falls back to first exact", "Paris, XX", hits, "b"},
		{"comma that is not a country stays in the name", "Washington, D.C.", []FlixBusCity{
			{ID: "x", Name: "Washington", Country: "US"},
			{ID: "y", Name: "Washington, D.C.", Country: "US"},
		}, "y"},
		{"country with no exact name there takes the first exact name", "Paris, US", []FlixBusCity{
			{ID: "a", Name: "Paris Beauvais", Country: "US"},
			{ID: "b", Name: "Paris", Country: "FR"},
		}, "b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cities[pickCity(c.cities, c.query)].ID; got != c.want {
				t.Errorf("pickCity(%q) = %q, want %q", c.query, got, c.want)
			}
		})
	}
}

// TestResolveAndSearch_CountryQualifiedPick drives a "City, CC" query through
// the shared stub and resolveAndSearch: the autocomplete is served, and the
// city IDs that reach the route search are the country's exact match.
func TestResolveAndSearch_CountryQualifiedPick(t *testing.T) {
	mk := func(id, name, country string) flixbusAutocompleteItem {
		return flixbusAutocompleteItem{ID: id, Name: name, Country: country, IsFlixbusCity: true}
	}
	withFlixBusAutocomplete(t, []flixbusAutocompleteItem{
		mk("1", "Paris Beauvais", "FR"), mk("2", "Paris", "US"), mk("3", "Paris", "FR"),
	})
	var from, to string
	_, err := resolveAndSearch(context.Background(), "Paris, FR", "Paris", "FlixBus", flixBusPickedCities,
		func(f, t FlixBusCity) ([]models.GroundRoute, error) {
			from, to = f.ID, t.ID
			return nil, nil
		})
	if err != nil {
		t.Fatalf("resolveAndSearch: %v", err)
	}
	// The stub answers every query alike: "Paris, FR" picks the French Paris,
	// the bare "Paris" the first exact name.
	if from != "3" || to != "2" {
		t.Errorf("route search got cities %q -> %q, want 3 -> 2", from, to)
	}
}

// TestFlixBusPickedCities_ExactNameFirst pins the production path: with the
// partial-name hit listed first, the exact city still leads the list.
func TestFlixBusPickedCities_ExactNameFirst(t *testing.T) {
	mk := func(id, name string) flixbusAutocompleteItem {
		return flixbusAutocompleteItem{ID: id, Name: name, Country: "DE", IsFlixbusCity: true}
	}
	withFlixBusAutocomplete(t, []flixbusAutocompleteItem{mk("1", "Berlin Schönefeld"), mk("2", "Berlin")})
	cities, err := flixBusPickedCities(context.Background(), "Berlin")
	if err != nil || len(cities) != 2 {
		t.Fatalf("flixBusPickedCities: %d cities, err %v", len(cities), err)
	}
	if cities[0].ID != "2" {
		t.Errorf("first city = %q (%s), want the exact match 2", cities[0].ID, cities[0].Name)
	}
}
