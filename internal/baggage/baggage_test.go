package baggage

import (
	"strings"
	"testing"
)

func TestGet_KnownAirline(t *testing.T) {
	ab, ok := Get("KL")
	if !ok {
		t.Fatal("expected KL to be found")
	}
	if ab.Code != "KL" {
		t.Errorf("Code = %q, want KL", ab.Code)
	}
	if ab.Name != "KLM" {
		t.Errorf("Name = %q, want KLM", ab.Name)
	}
	if ab.CarryOnMaxKg != 12 {
		t.Errorf("CarryOnMaxKg = %v, want 12", ab.CarryOnMaxKg)
	}
	if !ab.PersonalItem {
		t.Error("expected PersonalItem = true for KLM")
	}
	if ab.CheckedIncluded != 0 {
		t.Errorf("CheckedIncluded = %d, want 0", ab.CheckedIncluded)
	}
}

func TestGet_UnknownAirline(t *testing.T) {
	_, ok := Get("XX")
	if ok {
		t.Error("expected XX to not be found")
	}
}

func TestGet_LCCOverheadOnly(t *testing.T) {
	ab, ok := Get("FR")
	if !ok {
		t.Fatal("expected FR (Ryanair) to be found")
	}
	if !ab.OverheadOnly {
		t.Error("expected Ryanair OverheadOnly = true")
	}
	if ab.CheckedIncluded != 0 {
		t.Errorf("Ryanair CheckedIncluded = %d, want 0", ab.CheckedIncluded)
	}
}

func TestGet_WizzAir(t *testing.T) {
	ab, ok := Get("W6")
	if !ok {
		t.Fatal("expected W6 (Wizz Air) to be found")
	}
	if !ab.OverheadOnly {
		t.Error("expected Wizz Air OverheadOnly = true")
	}
}

func TestAll_ReturnsSorted(t *testing.T) {
	all := All()
	if len(all) == 0 {
		t.Fatal("All() returned empty slice")
	}
	for i := 1; i < len(all); i++ {
		if all[i].Code < all[i-1].Code {
			t.Errorf("All() not sorted: %q < %q at index %d", all[i].Code, all[i-1].Code, i)
		}
	}
}

func TestAll_ContainsExpectedAirlines(t *testing.T) {
	all := All()
	codes := make(map[string]bool, len(all))
	for _, ab := range all {
		codes[ab.Code] = true
	}

	required := []string{"KL", "AY", "AF", "LH", "BA", "IB", "LX", "OS", "LO", "SK", "AZ", "TP", "TK", "QR", "EK", "SQ", "FR", "W6", "U2", "DY", "BT", "VY", "F9", "B6"}
	for _, code := range required {
		if !codes[code] {
			t.Errorf("All() missing airline %q", code)
		}
	}
}

func TestBaggageNote_OverheadOnly(t *testing.T) {
	note := BaggageNote("FR")
	if !strings.Contains(note, "⚠️") {
		t.Errorf("expected warning emoji in Ryanair note, got: %q", note)
	}
	if !strings.Contains(note, "under-seat") {
		t.Errorf("expected 'under-seat' in Ryanair note, got: %q", note)
	}
}

func TestBaggageNote_NoWeightLimit(t *testing.T) {
	note := BaggageNote("BA")
	if note != "✓ British Airways allows a cabin bag" {
		t.Errorf("BA note = %q", note)
	}
}

func TestBaggageNote_Normal(t *testing.T) {
	note := BaggageNote("IB")
	if !strings.Contains(note, "10kg") {
		t.Errorf("expected '10kg' in IB note, got: %q", note)
	}
	if !strings.Contains(note, "hidden city") {
		t.Errorf("expected 'hidden city' in IB note, got: %q", note)
	}
}

func TestBaggageNote_Unknown(t *testing.T) {
	note := BaggageNote("ZZ")
	if note != "" {
		t.Errorf("expected empty note for unknown airline, got: %q", note)
	}
}

func TestAirlineNotesAvoidSubjectiveQualityClaims(t *testing.T) {
	for _, airline := range All() {
		if strings.Contains(airline.Notes, "world's best airline") {
			t.Fatalf("%s note should avoid unsupported ranking claims", airline.Code)
		}
		if strings.Contains(airline.Notes, "excellent business class") {
			t.Fatalf("%s note should avoid subjective cabin-quality claims", airline.Code)
		}
		if strings.Contains(airline.Notes, "generous allowances across all classes") {
			t.Fatalf("%s note should avoid subjective baggage-allowance claims", airline.Code)
		}
	}
}

func TestFormatKg(t *testing.T) {
	tests := []struct {
		kg   float64
		want string
	}{
		{12, "12kg"},
		{8, "8kg"},
		{7.5, "7.5kg"},
		{10, "10kg"},
	}
	for _, tc := range tests {
		got := formatKg(tc.kg)
		if got != tc.want {
			t.Errorf("formatKg(%v) = %q, want %q", tc.kg, got, tc.want)
		}
	}
}

func TestFindByNameOrCode(t *testing.T) {
	for in, want := range map[string]string{
		"ay": "AY", "Finnair": "AY", "BRITISH airways": "BA", " klm ": "KL", "turkish": "TK", "easyJet": "U2",
		"air": "", "a": "", "": "", "Pan Am": "",
	} {
		if ab, ok := Find(in); ab.Code != want || ok != (want != "") {
			t.Errorf("Find(%q) = %q, %v; want %q", in, ab.Code, ok, want)
		}
	}
}

// The rules read on the airlines' own pages must reach the reader: the small
// bag with its size, whether the cabin bag is free, and the checked bag.
func TestLinesStateTheRules(t *testing.T) {
	for _, tc := range []struct {
		code string
		want []string
	}{
		{"U2", []string{"45x36x20 cm", "Cabin bag:  costs extra", "2026-12-29"}},
		{"BT", []string{"Checked:    costs extra, from about EUR 25"}},
		{"AZ", []string{"under the seat, 30x40x15 cm (not confirmed)", "Cabin bag:  free (8kg, 55x35x25 cm), not confirmed"}},
		{"EK", []string{"under the seat (not confirmed)", "Cabin bag:  free (7kg, 55x38x22 cm)\n"}},
		{"LH", []string{"40x30x15 cm", "Cabin bag:  costs extra", "Checked:    costs extra", "2026-12-29"}},
		{"BA", []string{"Cabin bag:  free (56x45x25 cm)", "Checked:    costs extra"}},
		{"QR", []string{"Checked:    free (20kg)"}},
		{"LO", []string{"could not read these rules on the airline's own site"}},
	} {
		ab, ok := Get(tc.code)
		if !ok {
			t.Fatalf("no rules for %s", tc.code)
		}
		text := strings.Join(ab.Lines(), "\n")
		for _, want := range tc.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: %q missing in:\n%s", tc.code, want, text)
			}
		}
	}
}

// Every airline says when its rules were read, or that they were not.
func TestEveryAirlineIsConfirmedOrSaysSo(t *testing.T) {
	var open []string
	for _, ab := range All() {
		_, checked := ab.Row()
		if ab.CheckedOn == "" {
			open = append(open, ab.Code)
			if !strings.HasSuffix(checked, "(not confirmed)") {
				t.Errorf("%s does not say its rules are not confirmed: %q", ab.Code, checked)
			}
		} else if ab.SmallBag == "" && ab.Code != "EK" {
			t.Errorf("%s has no size for the small bag", ab.Code)
		}
		if ab.CheckedIncluded > 0 && ab.CheckedKg == 0 {
			t.Errorf("%s includes a checked bag of no weight", ab.Code)
		}
	}
	if got := strings.Join(open, " "); got != "DY LO TK" {
		t.Errorf("airlines not confirmed = %q, want DY LO TK", got)
	}
}

// An allowance that was not confirmed is not promised to the hidden-city
// traveller, who can take a cabin bag only.
func TestBaggageNote_NotConfirmed(t *testing.T) {
	for _, code := range []string{"AZ", "LO", "TK"} {
		if note := BaggageNote(code); !strings.Contains(note, "check on its site") {
			t.Errorf("%s: %q", code, note)
		}
	}
}
