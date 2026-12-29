package preferences

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSetHomeAirports(t *testing.T) {
	p := Default()
	if err := p.SetHomeAirports([]string{"Helsinki", "ams"}); err != nil || !slices.Equal(p.HomeAirports, []string{"HEL", "AMS"}) {
		t.Fatalf("home airports = %v, %v", p.HomeAirports, err)
	}
	for typed, want := range map[string]string{"xx": "not an IATA airport code", "London": "several airports"} {
		if err := p.SetHomeAirports([]string{"TLL", typed}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", typed, err, want)
		}
	}
	if !slices.Equal(p.HomeAirports, []string{"HEL", "AMS"}) {
		t.Errorf("a refused name changed the saved airports to %v", p.HomeAirports)
	}
}

// Older versions saved whatever was typed. A city becomes its airport; codes
// and names that mean no single airport stay as written.
func TestLoadFrom_HomeAirportSavedAsACity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preferences.json")
	if err := os.WriteFile(path, []byte(`{"home_airports":["Helsinki","JFK","QKX","London","xx"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"HEL", "JFK", "QKX", "London", "xx"}; !slices.Equal(p.HomeAirports, want) {
		t.Errorf("home airports = %v, want %v", p.HomeAirports, want)
	}
}
