package preferences

import "testing"

func TestMatchesBucketRegions(t *testing.T) {
	if !MatchesBucket("Reykjavik", "KEF", []string{"Iceland"}) {
		t.Fatal("Iceland should match Reykjavik")
	}
	if !MatchesBucket("Split", "", []string{"Balkan"}) {
		t.Fatal("Balkan should match Split")
	}
	if MatchesBucket("Brussels", "BRU", []string{"Iceland", "Balkans"}) {
		t.Fatal("Brussels is not on the Iceland or Balkans list")
	}
	if !MatchesBucket("Tokyo", "NRT", []string{"NRT"}) {
		t.Fatal("airport code should match")
	}
	if !MatchesBucket("Reykjavík", "", []string{"Iceland"}) || !MatchesBucket("Keflavík", "", []string{"Iceland"}) {
		t.Fatal("accented Icelandic names should match Iceland")
	}
}

// TestFold pins Fold, which ground's Ferryhopper gate also uses: it lowercases,
// strips accents and trims, and keeps the inner spaces and brackets that the
// gate splits names on.
func TestFold(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"Reykjavík", "reykjavik"},
		{"TRAVEMÜNDE", "travemunde"},
		{"  Świnoujście  ", "swinoujscie"},
		{"THIRA (SANTORINI)", "thira (santorini)"},
		{"HELSINKI - VUOSAARI\r", "helsinki - vuosaari"},
		{"", ""},
		// MIK-11555: letters with no base-plus-mark split, and Greek tonos.
		{"Łódź", "lodz"},
		{"Tromsø", "tromso"},
		{"Ærøskøbing", "aeroskobing"},
		{"Straße", "strasse"},
		{"Đakovo", "dakovo"},
		{"Tǿkyo", "tokyo"}, // precomposed ø with acute (review 141259Z)
	} {
		if got := Fold(c.in); got != c.want {
			t.Errorf("Fold(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestFoldKeepsLetterMarks pins that Fold drops marks that are accents (Latin,
// Greek tonos) and keeps marks that make another letter: Cyrillic й is not и,
// kana が is not か.
func TestFoldKeepsLetterMarks(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"Αθήνα", "Αθηνα", true},
		{"Ηράκλειο", "ΗΡΑΚΛΕΙΟ", true},
		{"ΠΕΙΡΑΙΑΣ", "Πειραιάς", true}, // final sigma (review 141259Z)
		{"Йошкар-Ола", "Иошкар-Ола", false},
		{"ёлка", "елка", false},
		{"が", "か", false},
	} {
		if got := Fold(c.a) == Fold(c.b); got != c.same {
			t.Errorf("Fold(%q) == Fold(%q) is %v, want %v", c.a, c.b, got, c.same)
		}
	}
}
