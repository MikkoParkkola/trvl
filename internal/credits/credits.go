// Package credits holds the credit line each free data source asks for, in one
// place, so the CLI, the JSON and MCP answers and LEGAL.md cannot drift apart.
// A line is shown only when its source was used for that answer.
package credits

import (
	"context"
	"strings"
	"sync"
)

// Source ids. Each has the wording that source's terms ask for and its link.
const (
	SunriseSunset = "sunrise-sunset"
	CityBikes     = "citybikes"
	OpenMeteo     = "open-meteo"
	OpenStreetMap = "openstreetmap"
	Wikivoyage    = "wikivoyage"
	Geoapify      = "geoapify"
	ExchangeRates = "exchangerate-api"
	Baolau        = "baolau"
)

type source struct{ text, url string }

var sources = map[string]source{
	SunriseSunset: {"Sun times: sunrise-sunset.org", "https://sunrise-sunset.org"},
	CityBikes:     {"Bike-share data: CityBikes", "https://citybik.es"},
	OpenMeteo:     {"Weather data by Open-Meteo.com, CC BY 4.0", "https://open-meteo.com"},
	OpenStreetMap: {"© OpenStreetMap contributors", "https://www.openstreetmap.org/copyright"},
	Geoapify:      {"Places data: Geoapify", "https://www.geoapify.com"},
	Wikivoyage:    {"Guide text from Wikivoyage, CC BY-SA 3.0", "https://en.wikivoyage.org"},
	ExchangeRates: {"Rates By Exchange Rate API", "https://www.exchangerate-api.com"},
	Baolau:        {"Train, bus and ferry data: Baolau", "https://www.baolau.com"},
}

// Line is the credit for one source: its wording and its link, or "" for an
// unknown id.
func Line(id string) string {
	s, ok := sources[id]
	if !ok {
		return ""
	}
	return s.text + " (" + s.url + ")"
}

// Lines joins the credits of the given sources into one line, each source
// once, in the order given. Unknown ids are skipped.
func Lines(ids ...string) string {
	seen := map[string]bool{}
	var parts []string
	for _, id := range ids {
		if seen[id] || Line(id) == "" {
			continue
		}
		seen[id] = true
		parts = append(parts, Line(id))
	}
	return strings.Join(parts, "; ")
}

type collectorKey struct{}

// Collector records which sources an answer used.
type Collector struct {
	mu  sync.Mutex
	ids []string
}

// WithCollector returns a context whose answer records the sources it uses.
func WithCollector(ctx context.Context) (context.Context, *Collector) {
	c := &Collector{}
	return context.WithValue(ctx, collectorKey{}, c), c
}

// Mark records that the answer under ctx used a source. Without a collector in
// ctx it does nothing.
func Mark(ctx context.Context, id string) {
	c, _ := ctx.Value(collectorKey{}).(*Collector)
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, have := range c.ids {
		if have == id {
			return
		}
	}
	c.ids = append(c.ids, id)
}

// Line is the one credit line for everything recorded, or "".
func (c *Collector) Line() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Lines(c.ids...)
}
