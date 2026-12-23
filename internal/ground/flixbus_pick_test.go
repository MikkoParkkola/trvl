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
		{"unknown country code stays in the name, first hit wins", "Paris, XX", hits, "a"},
		{"Washington, DC is a city name, not country DC", "Washington, DC", []FlixBusCity{
			{ID: "x", Name: "Washington", Country: "US"},
			{ID: "y", Name: "Washington, DC", Country: "US"},
		}, "y"},
		{"comma that is not a country stays in the name", "Washington, D.C.", []FlixBusCity{
			{ID: "x", Name: "Washington", Country: "US"},
			{ID: "y", Name: "Washington, D.C.", Country: "US"},
		}, "y"},
		{"country takes its own city even when not exact", "Paris, US", []FlixBusCity{
			{ID: "a", Name: "Paris Beauvais", Country: "US"},
			{ID: "b", Name: "Paris", Country: "FR"},
		}, "a"},
		{"state-suffixed name qualifies in its country", "Cambridge, CA", []FlixBusCity{
			{ID: "a", Name: "Cambridge", Country: "GB"},
			{ID: "b", Name: "Cambridge,ON", Country: "CA"},
		}, "b"},
		{"country with no such city is no match, not another country's city", "Paris, US", []FlixBusCity{
			{ID: "a", Name: "Baton Rouge, LA", Country: "US"},
			{ID: "b", Name: "Paris", Country: "FR"},
		}, ""},
		{"a name that only starts the same letters is not a candidate", "Paris, US", []FlixBusCity{
			{ID: "a", Name: "Parisot", Country: "US"},
		}, ""},
		{"a same-country prefix listed before the exact name does not win", "Paris, FR", []FlixBusCity{
			{ID: "a", Name: "Paris Beauvais", Country: "FR"},
			{ID: "b", Name: "Paris", Country: "FR"},
		}, "b"},
		{"no hits is no match", "Paris", nil, ""},
		// MIK-11555. INVENTED fixture data (ids, names, order), not a saved
		// FlixBus answer: an unaccented query must find the accented city
		// even when it is not the first hit, with or without a country.
		{"unaccented name finds the accented city", "Queretaro", []FlixBusCity{
			{ID: "a", Name: "San Juan del Rio", Country: "MX"},
			{ID: "b", Name: "Querétaro", Country: "MX"},
		}, "b"},
		{"unaccented name finds the accented city in its country", "Queretaro, MX", []FlixBusCity{
			{ID: "a", Name: "San Juan del Rio", Country: "MX"},
			{ID: "b", Name: "Querétaro", Country: "MX"},
		}, "b"},
		// INVENTED: two cities that differ only by an accent; each exact
		// spelling keeps its own city, unaccented listed first and second.
		{"exact accented name beats an accentless one", "Querétaro", []FlixBusCity{
			{ID: "a", Name: "Queretaro", Country: "MX"},
			{ID: "b", Name: "Querétaro", Country: "MX"},
		}, "b"},
		{"exact unaccented name beats an accented one", "Queretaro", []FlixBusCity{
			{ID: "a", Name: "Querétaro", Country: "MX"},
			{ID: "b", Name: "Queretaro", Country: "MX"},
		}, "b"},
		{"exact accented name beats an accentless one in its country", "Querétaro, MX", []FlixBusCity{
			{ID: "a", Name: "Queretaro", Country: "MX"},
			{ID: "b", Name: "Querétaro", Country: "MX"},
		}, "b"},
		{"accentless prefix qualifies in its country", "Queretaro, MX", []FlixBusCity{
			{ID: "a", Name: "Querétaro, QRO", Country: "MX"},
		}, "a"},
		// INVENTED fixtures for the review of MIK-11555 (gpt 134922Z).
		{"decomposed accents are the typed spelling", "Querétaro", []FlixBusCity{
			{ID: "a", Name: "Queretaro", Country: "MX"},
			{ID: "b", Name: "Querétaro", Country: "MX"},
		}, "b"},
		{"decomposed accents are the typed spelling in its country", "Querétaro, MX", []FlixBusCity{
			{ID: "a", Name: "Queretaro", Country: "MX"},
			{ID: "b", Name: "Querétaro", Country: "MX"},
		}, "b"},
		{"a prefix as typed beats an accentless prefix", "Queretaro, MX", []FlixBusCity{
			{ID: "a", Name: "Querétaro, QRO", Country: "MX"},
			{ID: "b", Name: "Queretaro, QRO", Country: "MX"},
		}, "b"},
		{"an accentless full name beats a prefix; other countries do not count", "Queretaro, MX", []FlixBusCity{
			{ID: "a", Name: "Querétaro", Country: "ES"},
			{ID: "b", Name: "Queretaro Centro", Country: "MX"},
			{ID: "c", Name: "Querétaro", Country: "MX"},
		}, "c"},
		// INVENTED: letters with no accent mark to drop, and Greek tonos.
		{"Lodz finds Łódź", "Lodz", []FlixBusCity{
			{ID: "a", Name: "Lublin", Country: "PL"},
			{ID: "b", Name: "Łódź", Country: "PL"},
		}, "b"},
		{"Tromso finds Tromsø in its country", "Tromso, NO", []FlixBusCity{
			{ID: "a", Name: "Tromsø", Country: "NO"},
		}, "a"},
		{"Greek without tonos finds the city with it", "Αθηνα", []FlixBusCity{
			{ID: "a", Name: "Πάτρα", Country: "GR"},
			{ID: "b", Name: "Αθήνα", Country: "GR"},
		}, "b"},
		{"й does not match и", "Йошкар-Ола, RU", []FlixBusCity{
			{ID: "a", Name: "Иошкар-Ола", Country: "RU"},
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			i, ok := pickCity(c.cities, c.query)
			got := ""
			if ok {
				got = c.cities[i].ID
			}
			if got != c.want {
				t.Errorf("pickCity(%q) = %q (ok %v), want %q", c.query, got, ok, c.want)
			}
		})
	}
}

func TestSplitCityQuery(t *testing.T) {
	for _, c := range []struct{ query, name, country string }{
		{"Berlin", "Berlin", ""},
		{"Berlin, DE", "Berlin", "DE"},
		{"Berlin,de", "Berlin", "DE"},
		{"London, UK", "London", "GB"},
		{"Washington, D.C.", "Washington, D.C.", ""},
		{"Washington, DC", "Washington, DC", ""},
		{"Paris, XX", "Paris, XX", ""},
		{"Paris, 12", "Paris, 12", ""},
		{"Paris, é", "Paris, é", ""},
		{"Paris, éé", "Paris, éé", ""},
		{"Paris, DEU", "Paris, DEU", ""},
	} {
		if name, country := splitCityQuery(c.query); name != c.name || country != c.country {
			t.Errorf("splitCityQuery(%q) = %q, %q; want %q, %q", c.query, name, country, c.name, c.country)
		}
	}
}

// TestSearchFlixBusByName_CountryQualifiedPick drives a "City, CC" query
// through the shared stub end to end: autocomplete is asked for the bare city
// name, and the route search receives the country's exact match for the
// origin and the first exact name for the bare destination.
func TestSearchFlixBusByName_CountryQualifiedPick(t *testing.T) {
	mk := func(id, name, country string) flixbusAutocompleteItem {
		return flixbusAutocompleteItem{ID: id, Name: name, Country: country, IsFlixbusCity: true}
	}
	stub := withFlixBusAutocomplete(t, []flixbusAutocompleteItem{
		mk("1", "Paris Beauvais", "FR"), mk("2", "Paris", "US"), mk("3", "Paris", "FR"),
	})
	if _, err := searchFlixBusByName(context.Background(), "Paris, FR", "Paris", "2026-07-15", SearchOptions{}); err != nil {
		t.Fatalf("searchFlixBusByName: %v", err)
	}
	queries, searches := stub.snapshot()
	if len(queries) < 2 || queries[0] != "Paris" || queries[1] != "Paris" {
		t.Errorf("autocomplete queries = %q, want the bare city name twice", queries)
	}
	if len(searches) != 1 || searches[0] != [2]string{"3", "2"} {
		t.Errorf("route searches = %v, want one search 3 -> 2", searches)
	}
}

// TestFlixBusPickedCities_ExactNameFirst pins the production path: with the
// partial-name hit listed first, only the exact city comes back.
func TestFlixBusPickedCities_ExactNameFirst(t *testing.T) {
	mk := func(id, name string) flixbusAutocompleteItem {
		return flixbusAutocompleteItem{ID: id, Name: name, Country: "DE", IsFlixbusCity: true}
	}
	withFlixBusAutocomplete(t, []flixbusAutocompleteItem{mk("1", "Berlin Schönefeld"), mk("2", "Berlin")})
	cities, err := flixBusPickedCities(context.Background(), "Berlin")
	if err != nil || len(cities) != 1 {
		t.Fatalf("flixBusPickedCities: %d cities, err %v; want exactly the picked city", len(cities), err)
	}
	if cities[0].ID != "2" {
		t.Errorf("city = %q (%s), want the exact match 2", cities[0].ID, cities[0].Name)
	}
}
