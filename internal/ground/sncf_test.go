package ground

import (
	"strings"
	"testing"
)

func TestLookupSNCFStation(t *testing.T) {
	tests := []struct {
		city     string
		wantCode string
		wantOK   bool
	}{
		{"Paris", "FRPAR", true},
		{"paris", "FRPAR", true},
		{"PARIS", "FRPAR", true},
		{"  Paris  ", "FRPAR", true},
		{"Lyon", "FRLYS", true},
		{"Marseille", "FRMRS", true},
		{"Bordeaux", "FRBOJ", true},
		{"Nice", "FRNIC", true},
		{"Strasbourg", "FRSBG", true},
		{"Lille", "FRLIL", true},
		{"Toulouse", "FRTLS", true},
		{"Nantes", "FRNTE", true},
		{"Paris Nord", "FRPNO", true},
		{"Paris Gare de Lyon", "FRPLY", true},
		{"Paris Montparnasse", "FRPMO", true},
		{"Brussels", "BEBMI", true},
		{"Geneva", "CHGVA", true},
		{"Barcelona", "ESBCN", true},
		{"London", "GBSPX", true},
		{"Prague", "", false},
		{"", "", false},
		{"Nonexistent", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.city, func(t *testing.T) {
			station, ok := LookupSNCFStation(tt.city)
			if ok != tt.wantOK {
				t.Fatalf("LookupSNCFStation(%q) ok = %v, want %v", tt.city, ok, tt.wantOK)
			}
			if ok && station.Code != tt.wantCode {
				t.Errorf("Code = %q, want %q", station.Code, tt.wantCode)
			}
		})
	}
}

func TestLookupSNCFStation_Metadata(t *testing.T) {
	station, ok := LookupSNCFStation("Lyon")
	if !ok {
		t.Fatal("expected Lyon to be found")
	}
	if station.Name != "Lyon Part-Dieu" {
		t.Errorf("Name = %q, want %q", station.Name, "Lyon Part-Dieu")
	}
	if station.City != "Lyon" {
		t.Errorf("City = %q, want %q", station.City, "Lyon")
	}
	if station.Country != "FR" {
		t.Errorf("Country = %q, want %q", station.Country, "FR")
	}
}

func TestHasSNCFRoute(t *testing.T) {
	tests := []struct {
		from string
		to   string
		want bool
	}{
		{"Paris", "Lyon", true},       // Both French
		{"Paris", "Brussels", true},   // One French
		{"Brussels", "Paris", true},   // One French (reversed)
		{"Brussels", "Geneva", false}, // Neither French
		{"Paris", "Prague", false},    // Prague not in station list
		{"", "Paris", false},
		{"Paris", "", false},
	}

	for _, tt := range tests {
		name := tt.from + "->" + tt.to
		t.Run(name, func(t *testing.T) {
			got := HasSNCFRoute(tt.from, tt.to)
			if got != tt.want {
				t.Errorf("HasSNCFRoute(%q, %q) = %v, want %v", tt.from, tt.to, got, tt.want)
			}
		})
	}
}

func TestAllSNCFStationsHaveRequiredFields(t *testing.T) {
	for city, station := range sncfStations {
		if station.Code == "" {
			t.Errorf("station %q has empty Code", city)
		}
		if station.Name == "" {
			t.Errorf("station %q has empty Name", city)
		}
		if station.City == "" {
			t.Errorf("station %q has empty City", city)
		}
		if station.Country == "" {
			t.Errorf("station %q has empty Country", city)
		}
		if len(station.Code) != 5 {
			t.Errorf("station %q Code %q should be 5 characters", city, station.Code)
		}
	}
}

func TestSNCFStationCodesAreUppercase(t *testing.T) {
	for city, station := range sncfStations {
		if station.Code != strings.ToUpper(station.Code) {
			t.Errorf("station %q Code %q should be uppercase", city, station.Code)
		}
	}
}
