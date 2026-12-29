package preferences

import (
	"golang.org/x/text/currency"
	"golang.org/x/text/language"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// homeCurrency is the currency of the country airport code is in; "" when it is
// not known or the exchange rates trvl reads do not have it.
func homeCurrency(code string) string {
	country := models.AirportCountry(code)
	switch country {
	case "BG", "HR": // the euro, since the table in x/text was made
		return "EUR"
	case "KP", "MR", "VE": // no rate for the currency in the table
		return ""
	}
	region, err := language.ParseRegion(country)
	if err != nil {
		return ""
	}
	unit, ok := currency.FromRegion(region)
	if !ok {
		return ""
	}
	return unit.String()
}
