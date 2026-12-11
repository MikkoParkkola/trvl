package hotels

import (
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/models"
)

func TestParseUnverified(t *testing.T) {
	tests := []struct {
		raw     string
		want    UnverifiedPolicy
		wantErr string
	}{
		{raw: "", want: UnverifiedKeep},
		{raw: "keep", want: UnverifiedKeep},
		{raw: " DROP ", want: UnverifiedDrop},
		{raw: "strict", wantErr: `unsupported unverified value "strict" (valid: keep, drop)`},
	}
	for _, tt := range tests {
		got, err := ParseUnverified(tt.raw)
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ParseUnverified(%q) err = %v, want %q", tt.raw, err, tt.wantErr)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("ParseUnverified(%q) = %v, %v; want %v", tt.raw, got, err, tt.want)
		}
	}
}

func unverifiedNames(hs []models.HotelResult) string {
	var out []string
	for _, h := range hs {
		out = append(out, h.Name)
	}
	return strings.Join(out, ",")
}

// AC1/AC3: --property-type filters the merged results, exact match; a type we
// could not infer ("unknown") passes unless the caller asks to drop unverified.
func TestFilterHotels_PropertyTypeOnMergedResults(t *testing.T) {
	merged := []models.HotelResult{
		{Name: "h-hotel", PropertyType: "hotel"},
		{Name: "h-hostel", PropertyType: "hostel"},
		{Name: "h-rental", PropertyType: "vacation_rental"},
		{Name: "h-unknown", PropertyType: "unknown"},
		{Name: "h-empty"},
	}
	clone := func() []models.HotelResult { return append([]models.HotelResult(nil), merged...) }

	got := filterHotels(clone(), HotelSearchOptions{PropertyTypeFilter: "hostel"})
	if unverifiedNames(got) != "h-hostel,h-unknown,h-empty" {
		t.Errorf("hostel/keep = %s, want hostel plus the unverified rows", unverifiedNames(got))
	}
	for _, h := range got {
		if h.PropertyType == "hotel" {
			t.Errorf("hostel search returned a hotel: %+v", h)
		}
	}

	got = filterHotels(clone(), HotelSearchOptions{PropertyTypeFilter: "Hostel", Unverified: UnverifiedDrop})
	if unverifiedNames(got) != "h-hostel" {
		t.Errorf("hostel/drop = %s, want only the hostel", unverifiedNames(got))
	}

	got = filterHotels(clone(), HotelSearchOptions{PropertyTypeFilter: "apartment", Unverified: UnverifiedDrop})
	if len(got) != 0 {
		t.Errorf("apartment/drop = %s, want none: vacation_rental is its own type", unverifiedNames(got))
	}

	got = filterHotels(clone(), HotelSearchOptions{})
	if len(got) != len(merged) {
		t.Errorf("no property type = %s, want every row", unverifiedNames(got))
	}
}

// AC2/AC3: --stars N keeps unrated rows by default; with unverified=drop it
// removes them. Rated rows below N go either way.
func TestFilterHotels_StarsUnverified(t *testing.T) {
	merged := []models.HotelResult{
		{Name: "five", Stars: 5},
		{Name: "four", Stars: 4},
		{Name: "three", Stars: 3},
		{Name: "unrated", Stars: 0},
	}
	clone := func() []models.HotelResult { return append([]models.HotelResult(nil), merged...) }

	if got := filterHotels(clone(), HotelSearchOptions{Stars: 4}); unverifiedNames(got) != "five,four,unrated" {
		t.Errorf("stars 4/keep = %s, want today's behaviour (unrated kept)", unverifiedNames(got))
	}
	got := filterHotels(clone(), HotelSearchOptions{Stars: 4, Unverified: UnverifiedDrop})
	if unverifiedNames(got) != "five,four" {
		t.Errorf("stars 4/drop = %s, want five,four", unverifiedNames(got))
	}
	for _, h := range got {
		if h.Stars == 0 {
			t.Errorf("strict stars returned an unrated row: %+v", h)
		}
	}
	// With no stars filter, drop has nothing to verify.
	if got := filterHotels(clone(), HotelSearchOptions{Unverified: UnverifiedDrop}); len(got) != len(merged) {
		t.Errorf("drop without a filter = %s, want every row", unverifiedNames(got))
	}
}

func TestHotelSearchKey_SeparatesUnverified(t *testing.T) {
	base := HotelSearchOptions{CheckIn: "2027-03-01", CheckOut: "2027-03-03", Stars: 4}
	drop := base
	drop.Unverified = UnverifiedDrop
	if hotelSearchKey("Rome", base) == hotelSearchKey("Rome", drop) {
		t.Fatal("keep and drop share a search key")
	}
}
