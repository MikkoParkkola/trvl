package preferences

import (
	"fmt"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// homeAirportsAsCodes turns a home airport saved as a city name into its
// airport. One that names no single airport stays as it was written, and the
// search that uses it says so.
func (p *Preferences) homeAirportsAsCodes() {
	for i, typed := range p.HomeAirports {
		if code, err := models.AirportFor(typed); err == nil {
			p.HomeAirports[i] = code
		}
	}
}

// SetHomeAirports saves airport codes or city names as the home airports, the
// main one first. A name that is not one airport is refused and changes nothing.
// The first home also sets the currency, unless the user has chosen one.
func (p *Preferences) SetHomeAirports(typed []string) error {
	codes := make([]string, len(typed))
	for i, t := range typed {
		code, err := models.AirportFor(t)
		if err != nil {
			return fmt.Errorf("home airport: %w", err)
		}
		codes[i] = code
	}
	if len(p.HomeAirports) == 0 && len(codes) > 0 && !p.CurrencyChosen && p.DisplayCurrency == Default().DisplayCurrency {
		if own := homeCurrency(codes[0]); own != "" {
			p.DisplayCurrency = own
		}
	}
	p.HomeAirports = codes
	return nil
}
