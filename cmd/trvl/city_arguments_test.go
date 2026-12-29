package main

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestAirportArg(t *testing.T) {
	for _, tc := range []struct{ typed, want, wantErr string }{
		{" hel ", "HEL", ""},
		{"Sacramento", "SMF", ""},
		{"Tromsø", "TOS", ""},
		{"Pau", "PUF", ""},
		{"PAR", "PAR", ""}, // a code for a whole city stays a code
		{"London", "", `invalid origin: "London" has several airports; pass one of them:`},
		{"Springfield", "", `"Springfield" fits several places`},
		{"Nowhereville", "", `"Nowhereville" is not an IATA airport code`},
		{"", "", "invalid origin"},
	} {
		got, err := airportArg("origin", tc.typed)
		if got != tc.want || (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("airportArg(%q) = %q, %v; want %q, error %q", tc.typed, got, err, tc.want, tc.wantErr)
		}
	}
}

// Every command that searches airports must read its places through
// airportArg: a shared name is refused before anything is searched.
func TestCommandsRefuseASharedCityName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TRAVELPAYOUTS_TOKEN", "test")
	const d1, d2, d3, d4 = "2027-07-01", "2027-07-05", "2027-07-20", "2027-07-24"
	commands := map[string]func() *cobra.Command{
		"add":              watchAddCmd,
		"airport-transfer": airportTransferCmd,
		"arbitrage-report": arbitrageReportCmd,
		"awards":           awardsCmd,
		"dates":            datesCmd,
		"discover":         discoverCmd,
		"explore":          exploreCmd,
		"grid":             gridCmd,
		"hacks":            hacksCmd,
		"hidden-city":      hiddenCityCmd,
		"lounges":          loungesCmd,
		"multi-city":       multiCityCmd,
		"nested":           nestedCmd,
		"optimize":         optimizeCmd,
		"plan-all":         planAllCmd,
		"pricetrends":      pricetrendsCmd,
		"suggest":          suggestCmd,
		"trip":             tripCmd,
		"trip-cost":        tripCostCmd,
		"weekend":          weekendCmd,
		"when":             whenCmd,
	}
	for _, line := range [][]string{
		{"grid", "HEL", "Springfield"},
		{"grid", "Springfield", "HEL"},
		{"dates", "HEL", "Springfield"},
		{"dates", "Springfield", "HEL"},
		{"explore", "Springfield"},
		{"weekend", "Springfield", "--month", "2027-07"},
		{"lounges", "Springfield"},
		{"discover", "--origin", "Springfield", "--from", d1, "--until", d3, "--budget", "500"},
		{"when", "--origin", "HEL", "--to", "Springfield", "--from", d1, "--until", d3},
		{"when", "--origin", "Springfield", "--to", "HEL", "--from", d1, "--until", d3},
		{"multi-city", "Springfield", "--visit", "BCN", "--dates", d1 + "," + d3},
		{"multi-city", "HEL", "--visit", "Springfield", "--dates", d1 + "," + d3},
		{"suggest", "HEL", "Springfield", "--around", d1},
		{"trip", "HEL", "Springfield", "--depart", d1, "--return", d2},
		{"trip-cost", "HEL", "Springfield", "--depart", d1, "--return", d2},
		{"awards", "HEL", "Springfield"},
		{"hacks", "HEL", "Springfield", d1},
		{"nested", "HEL", "Springfield", d1, d2, d3, d4},
		{"hidden-city", "HEL", "FRA", "Springfield", "--price", "100"},
		{"optimize", "HEL", "Springfield", "--depart", d1},
		{"arbitrage-report", "HEL", "Springfield", d1},
		{"plan-all", "HEL", "Springfield", d1},
		{"pricetrends", "HEL", "Springfield"},
		{"airport-transfer", "Springfield", "City Hall", d1},
		{"add", "HEL", "Springfield", "--depart", d1},
	} {
		err := executeCommandExpectError(t, commands[line[0]](), line[1:]...)
		if err == nil || !strings.Contains(err.Error(), `"Springfield" fits several places`) {
			t.Errorf("trvl %s: err = %v, want the airports named Springfield", strings.Join(line, " "), err)
		}
	}
}
