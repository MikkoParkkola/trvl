package destinations

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// countriesTSV holds name, capital, currencies, languages and region of every country. It ships with
// trvl because these facts change about once a year, while the free services for them come and go.
//
//go:embed countries.tsv
var countriesTSV string

// countries maps ISO 3166-1 alpha-2 codes (and XK for Kosovo) to the facts in countriesTSV.
var countries = func() map[string]models.CountryInfo {
	table := make(map[string]models.CountryInfo)
	list := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == '|' })
	}
	for line := range strings.Lines(countriesTSV) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		table[f[0]] = models.CountryInfo{
			Code: f[0], Name: f[1], Capital: f[2], Currencies: list(f[3]), Languages: list(f[4]), Region: f[5],
		}
	}
	return table
}()

// FetchCountry returns the facts trvl carries for a country code, in upper or lower case.
func FetchCountry(countryCode string) (models.CountryInfo, error) {
	c, ok := countries[strings.ToUpper(countryCode)]
	if !ok {
		return models.CountryInfo{Languages: []string{}, Currencies: []string{}}, fmt.Errorf("no country data for code %q", countryCode)
	}
	c.Currencies = slices.Clone(c.Currencies)
	c.Languages = slices.Clone(c.Languages)
	return c, nil
}
