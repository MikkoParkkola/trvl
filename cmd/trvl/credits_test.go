package main

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/destinations"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/weather"
)

func TestCardsPrintTheirCreditLine(t *testing.T) {
	guide := &models.WikivoyageGuide{Location: "Oslo", URL: "u", Sections: map[string]string{}, Attribution: "credit-guide"}
	if out := captureStdout(t, func() { _ = formatGuideCard(guide) }); !strings.Contains(out, "credit-guide") {
		t.Errorf("guide card lacks its credit: %q", out)
	}
	near := &destinations.NearbyResult{
		POIs:        []models.NearbyPOI{{Name: "Cafe", Type: "cafe", Distance: 10}},
		Attribution: "credit-nearby",
	}
	if out := captureStdout(t, func() { _ = formatNearbyCard(near) }); !strings.Contains(out, "credit-nearby") {
		t.Errorf("nearby card lacks its credit: %q", out)
	}
	wx := &weather.WeatherResult{
		Success:     true,
		City:        "Oslo",
		Forecasts:   []weather.Forecast{{Date: "2026-07-01", TempMin: 10, TempMax: 20, Description: "Clear"}},
		Attribution: "credit-weather",
	}
	if out := captureStdout(t, func() { _ = printWeatherTable(wx, "2026-07-01", "2026-07-01") }); !strings.Contains(out, "credit-weather") {
		t.Errorf("weather table lacks its credit: %q", out)
	}
}
