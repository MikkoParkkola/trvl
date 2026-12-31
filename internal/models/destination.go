package models

import (
	"fmt"
	"strings"
)

// DestinationInfo aggregates travel intelligence for a city or region.
type DestinationInfo struct {
	Location string       `json:"location"`
	Country  CountryInfo  `json:"country"`
	Weather  WeatherInfo  `json:"weather"`
	Holidays []Holiday    `json:"holidays,omitempty"`
	Safety   SafetyInfo   `json:"safety"`
	Currency CurrencyInfo `json:"currency"`
	Timezone string       `json:"timezone"`
	// Note, when set, says the destination feeds are absent for this answer: the other fields are
	// empty, not "nothing to report", and must not be shown as data.
	Note string `json:"note,omitempty"`
	// Missing names the facts that could not be loaded: country, currency, holidays, safety, weather.
	Missing []string `json:"missing,omitempty"`
}

// MissingLine tells a reader which facts could not be loaded; empty when all were.
func (d *DestinationInfo) MissingLine() string {
	if len(d.Missing) == 0 {
		return ""
	}
	return "Not available: " + strings.Join(d.Missing, ", ")
}

// CountryInfo holds basic facts about a country.
type CountryInfo struct {
	Name       string   `json:"name"`
	Code       string   `json:"code"` // ISO 3166-1 alpha-2
	Capital    string   `json:"capital"`
	Languages  []string `json:"languages"`
	Currencies []string `json:"currencies"` // currency codes
	Region     string   `json:"region"`
}

// WeatherInfo holds current and forecast weather data.
type WeatherInfo struct {
	Current  WeatherDay   `json:"current,omitempty"`
	Forecast []WeatherDay `json:"forecast,omitempty"`
}

// WeatherDay represents weather for a single day.
type WeatherDay struct {
	Date          string  `json:"date"`
	TempHigh      float64 `json:"temp_high_c"`
	TempLow       float64 `json:"temp_low_c"`
	Precipitation float64 `json:"precipitation_mm"`
	Description   string  `json:"description"`
}

// Holiday represents a public or bank holiday.
type Holiday struct {
	Date string `json:"date"`
	Name string `json:"name"`
	Type string `json:"type"` // public, bank, etc.
}

// SafetyInfo holds travel advisory information.
type SafetyInfo struct {
	Level       float64 `json:"level,omitempty"`     // 1 (lowest risk) to LevelMax; absent when there is none
	LevelMax    int     `json:"level_max,omitempty"` // top of the scale
	Advisory    string  `json:"advisory"`            // e.g. "Exercise Increased Caution"
	Source      string  `json:"source"`
	LastUpdated string  `json:"last_updated"`
	URL         string  `json:"url,omitempty"` // the full advice
}

// Summary is the advice in one line: its level and date when there is one, and always its source.
func (s SafetyInfo) Summary() string {
	line, origin := s.Advisory, s.Source
	if s.Level > 0 {
		line = fmt.Sprintf("Level %.0f of %d - %s", s.Level, s.LevelMax, s.Advisory)
	}
	if s.LastUpdated != "" {
		origin += ", updated " + s.LastUpdated
	}
	return line + " (" + origin + ")"
}

// CurrencyInfo holds exchange rate data for the destination.
type CurrencyInfo struct {
	LocalCurrency string  `json:"local_currency"`
	ExchangeRate  float64 `json:"exchange_rate,omitempty"` // vs EUR; absent when the source has none
	BaseCurrency  string  `json:"base_currency"`           // EUR
	// Attribution is the credit line for the rate source; empty when no rate is shown.
	Attribution string `json:"attribution,omitempty"`
}

// WikivoyageGuide holds a structured travel guide from Wikivoyage.
type WikivoyageGuide struct {
	Location string            `json:"location"`
	Summary  string            `json:"summary"`
	Sections map[string]string `json:"sections"` // "See" -> "...", "Eat" -> "..."
	URL      string            `json:"url"`
	// Attribution is the credit line Wikivoyage's licence asks for.
	Attribution string `json:"attribution,omitempty"`
}

// NearbyPOI represents a point of interest near a location.
type NearbyPOI struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
	Distance int     `json:"distance_m"`
	Cuisine  string  `json:"cuisine,omitempty"`
	Hours    string  `json:"opening_hours,omitempty"`
	Phone    string  `json:"phone,omitempty"`
	Website  string  `json:"website,omitempty"`
}

// Event represents a local event during travel dates.
type Event struct {
	Name       string `json:"name"`
	Date       string `json:"date"`
	Time       string `json:"time,omitempty"`
	Venue      string `json:"venue"`
	Type       string `json:"type"`
	URL        string `json:"url,omitempty"`
	PriceRange string `json:"price_range,omitempty"`
}

// RatedPlace represents a venue with user ratings from Foursquare.
type RatedPlace struct {
	Name       string  `json:"name"`
	Rating     float64 `json:"rating"`
	Category   string  `json:"category"`
	Cuisine    string  `json:"cuisine,omitempty"`
	PriceLevel int     `json:"price_level"`
	Distance   int     `json:"distance_m"`
	Address    string  `json:"address"`
	Tip        string  `json:"tip,omitempty"`
}

// Attraction represents a tourist attraction from OpenTripMap.
type Attraction struct {
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Description  string `json:"description,omitempty"`
	WikipediaURL string `json:"wikipedia_url,omitempty"`
	Distance     int    `json:"distance_m"`
}
