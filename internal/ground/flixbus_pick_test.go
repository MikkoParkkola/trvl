package ground

import (
	"context"
	"testing"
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
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.cities[pickCity(c.cities, c.query)].ID; got != c.want {
				t.Errorf("pickCity(%q) = %q, want %q", c.query, got, c.want)
			}
		})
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
