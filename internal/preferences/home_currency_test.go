package preferences

import "testing"

func TestFirstHomeSetsTheCurrency(t *testing.T) {
	for home, want := range map[string]string{
		"JFK": "USD", "LHR": "GBP", "NRT": "JPY", "HEL": "EUR", "SOF": "EUR", "ZAG": "EUR", "CCS": "EUR",
	} {
		p := Default()
		if err := p.SetHomeAirports([]string{home}); err != nil {
			t.Fatal(err)
		}
		if p.DisplayCurrency != want {
			t.Errorf("home %s: currency %s, want %s", home, p.DisplayCurrency, want)
		}
	}
}

func TestHomeKeepsAChosenCurrency(t *testing.T) {
	chosen := Default()
	chosen.DisplayCurrency = "CHF"
	euro := Default()
	euro.CurrencyChosen = true
	moved := Default()
	moved.HomeAirports = []string{"HEL"} // saved before: the euro may be a choice
	for name, p := range map[string]*Preferences{"chosen": chosen, "euro": euro, "moved": moved} {
		want := p.DisplayCurrency
		if err := p.SetHomeAirports([]string{"JFK"}); err != nil {
			t.Fatal(err)
		}
		if p.DisplayCurrency != want {
			t.Errorf("%s: currency %s, want %s", name, p.DisplayCurrency, want)
		}
	}
}
