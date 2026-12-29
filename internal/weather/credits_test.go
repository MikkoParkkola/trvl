package weather

import (
	"testing"

	"github.com/MikkoParkkola/trvl/internal/credits"
)

func TestSunTimesCarryTheirCredit(t *testing.T) {
	t.Parallel()
	res, err := parseSunTimes("Helsinki", []byte(`{"date":"2026-06-21","tzid":"Etc/UTC","sunrise":"05:00","sunset":"20:00","solar_noon":"12:30","sun_status":"normal"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Attribution != credits.Line(credits.SunriseSunset) {
		t.Errorf("sun credit = %q", res.Attribution)
	}
	bad, _ := parseSunTimes("Nowhere", []byte(`{"sunrise":"05:00","solar_noon":"12:30"}`))
	if bad.Attribution != "" {
		t.Errorf("a failed answer shows no credit, got %q", bad.Attribution)
	}
}

func TestForecastCarriesTheOpenMeteoCredit(t *testing.T) {
	t.Parallel()
	res := weatherResult("Helsinki", openMeteoResponse{})
	if !res.Success || res.Attribution != credits.Line(credits.OpenMeteo) {
		t.Fatalf("forecast result: %+v", res)
	}
}

func TestAirQualityCarriesTheOpenMeteoCredit(t *testing.T) {
	t.Parallel()
	res, err := parseAirQuality("Helsinki", []byte(`{"current":{"european_aqi":12}}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Attribution != credits.Line(credits.OpenMeteo) {
		t.Errorf("air quality credit = %q", res.Attribution)
	}
}
