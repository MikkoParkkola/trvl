package destinations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// GetDestinationInfo gathers travel facts for a location: the country from trvl's own table, and
// weather, holidays, safety and currency from four free services asked at the same time.
//
// A source that fails does not stop the others; its name goes into Missing. Without coordinates and
// a country code there is nothing to ask, so a failed geocoding is an error.
func GetDestinationInfo(ctx context.Context, location string, travelDates models.DateRange) (*models.DestinationInfo, error) {
	// Step 1: Geocode (required -- everything else depends on this).
	geo, err := Geocode(ctx, location)
	if err != nil {
		return nil, err
	}

	info := &models.DestinationInfo{
		Location: geo.DisplayName,
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	// Each lookup writes only its own fields of info.
	ask := func(name string, lookup func() error) {
		wg.Go(func() {
			if err := lookup(); err != nil {
				slog.Warn("destination fact not available", "fact", name, "error", err)
				mu.Lock()
				info.Missing = append(info.Missing, name)
				mu.Unlock()
			}
		})
	}

	country, countryErr := FetchCountry(geo.CountryCode)
	info.Country = country
	ask("country", func() error { return countryErr })
	ask("currency", func() error {
		if countryErr != nil {
			return countryErr
		}
		if len(country.Currencies) == 0 {
			return nil
		}
		currency, err := FetchCurrency(ctx, country.Currencies[0])
		if err != nil {
			currency = models.CurrencyInfo{LocalCurrency: country.Currencies[0], BaseCurrency: "EUR"}
		}
		info.Currency = currency
		if err == nil && currency.ExchangeRate <= 0 {
			err = fmt.Errorf("no exchange rate for %s", currency.LocalCurrency)
		}
		return err
	})
	ask("weather", func() (err error) {
		info.Weather, info.Timezone, err = FetchWeather(ctx, geo.Lat, geo.Lon)
		if err == nil && len(info.Weather.Forecast) == 0 {
			err = errors.New("no forecast in the answer")
		}
		return err
	})
	ask("holidays", func() (err error) {
		info.Holidays, err = FetchTripHolidays(ctx, geo.CountryCode, travelDates.CheckIn, travelDates.CheckOut)
		return err
	})
	ask("safety", func() (err error) {
		info.Safety, err = FetchSafety(ctx, geo.CountryCode)
		return err
	})
	wg.Wait()
	slices.Sort(info.Missing)

	return info, nil
}
