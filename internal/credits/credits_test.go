package credits

import (
	"context"
	"strings"
	"testing"
)

func TestEverySourceHasItsWordingAndLink(t *testing.T) {
	t.Parallel()
	want := map[string][]string{
		SunriseSunset: {"sunrise-sunset.org", "https://sunrise-sunset.org"},
		CityBikes:     {"CityBikes", "https://citybik.es"},
		OpenMeteo:     {"Open-Meteo.com", "CC BY 4.0", "https://open-meteo.com"},
		OpenStreetMap: {"© OpenStreetMap contributors", "https://www.openstreetmap.org/copyright"},
		Geoapify:      {"Geoapify", "https://www.geoapify.com"},
		Wikivoyage:    {"Wikivoyage", "CC BY-SA 3.0", "https://en.wikivoyage.org"},
		ExchangeRates: {"Rates By Exchange Rate API", "https://www.exchangerate-api.com"},
		Baolau:        {"Baolau", "https://www.baolau.com"},
	}
	for id, parts := range want {
		line := Line(id)
		for _, p := range parts {
			if !strings.Contains(line, p) {
				t.Errorf("%s: %q lacks %q", id, line, p)
			}
		}
	}
}

func TestLinesShowEachSourceOnceInOrderAndSkipUnknown(t *testing.T) {
	t.Parallel()
	got := Lines(OpenStreetMap, "nope", Wikivoyage, OpenStreetMap)
	if strings.Count(got, "OpenStreetMap") != 1 || strings.Index(got, "OpenStreetMap") > strings.Index(got, "Wikivoyage") || !strings.Contains(got, "; ") {
		t.Fatalf("Lines = %q", got)
	}
	if Lines() != "" || Lines("nope") != "" {
		t.Fatal("nothing used must give no line")
	}
}

func TestCollectorRecordsOnlyWhatWasMarkedAndOnlyOnce(t *testing.T) {
	t.Parallel()
	ctx, c := WithCollector(context.Background())
	Mark(ctx, ExchangeRates)
	Mark(ctx, ExchangeRates)
	if got := c.Line(); got != Line(ExchangeRates) {
		t.Fatalf("Line = %q", got)
	}
	// Without a collector Mark is a no-op and never panics.
	Mark(context.Background(), ExchangeRates)
	_, empty := WithCollector(context.Background())
	if empty.Line() != "" {
		t.Fatal("an answer that used nothing has no credit line")
	}
}
