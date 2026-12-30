package roommatch

import (
	"fmt"
	"strings"
	"testing"
)

// What an offer mentions and the matcher does not understand is not silence:
// it is never Same, not even under one name.
func TestMentionedButNotUnderstood(t *testing.T) {
	heron := func(text string) Offer { return room("Heron Suite", text) }
	king := func(bed string) Offer { return Offer{Name: "Deluxe King Room", Bed: bed} }
	for _, p := range []pair{
		// Hedges.
		{a: heron("1 king bed, sofa bed on request."), b: heron("2 twin beds."), why: byBed},
		{a: heron("Sea view may not be guaranteed."), b: heron("Sea view."), why: byView},
		{a: heron("The bed type cannot be guaranteed."), b: heron(""), why: byBed},
		{a: heron("Some suites have a private bathroom."), b: heron(""), why: byUnit},
		{a: heron("Smoking may be allowed."), b: heron(""), why: bySmoking},
		// Denials, and what stands beside them.
		{a: room("Deluxe Suite", "A suite with no sofa bed."), b: room("Deluxe Suite", "A sofa bed."), why: byBed},
		{a: heron("No balcony and a queen bed."), b: heron("A king bed."), why: byBed},
		{a: heron("There is no balcony and a king bed."), b: heron("There is a queen bed."), why: byBed},
		{a: heron("A sea view is not included."), b: heron("Sea view."), why: byView},
		{a: room("King Room", "It does not have a private bathroom."), b: room("King Room", "It has a private bathroom."), why: byUnit},
		{a: room("King Room with Balcony"), b: room("King Room with Balcony", "No balcony."), why: byFeature},
		{a: room("King Room with Balcony"), b: room("King Room", "Without terrace, balcony or fireplace."), why: byFeature},
		// Choices, and a second value or count.
		{a: heron("Sea or garden view."), b: heron("Sea and garden view."), why: byView},
		{a: heron("1 king bed or 1 sofa bed."), b: heron("1 king bed and 1 sofa bed."), why: byBed},
		{a: heron("1 king bed or 1 king bed and 1 sofa bed."), b: heron("1 king bed or 1 queen bed."), why: byBed},
		{a: heron("The first bedroom has 1 king bed. The other has 1 king bed."), b: heron("1 king bed."), why: byBed},
		{a: heron("1 king bed and 1 sofa bed."), b: heron("1 king bed and 2 sofa beds."), why: byBed},
		{a: room("Deluxe King Room", "This is a standard room."), b: room("Deluxe King Room"), why: byGrade},
		{a: room("Heron", "A villa with 1 king bed."), b: room("Heron", "A suite with 1 king bed."), why: byUnit},
		// Unread nouns and views.
		{a: king("1 King Bed | Futon"), b: king("1 King Bed"), why: byBed},
		{a: king("1 King Bed and 1 extra bed"), b: king("1 King Bed"), why: byBed},
		{a: king("1 King Bed, hammock"), b: king("1 King Bed"), why: byBed},
		{a: heron("A king bed or hammock."), b: heron("A king bed."), why: byBed},
		{a: heron("It has two beds."), b: heron(""), why: byBed},
		{a: heron("Views of Mount Heron."), b: heron("Views of Mount Egret."), why: byView},
		{a: heron("A sea view. A view of Mount Heron."), b: heron("A sea view."), why: byView},
		{a: heron("A view of the sea and Mount Heron."), b: heron("A sea view."), why: byView},
		{a: heron("Partial seaview."), b: heron("Sea view."), why: byView},
		{a: room("Deluxe King Room", "This room is accessible."), b: room("Deluxe King Room"), why: byAccess},
	} {
		p.want = NotSure
		check(t, p)
	}
}

// One test per cause of the last repair.
func TestLabelAndValue(t *testing.T) {
	heron := func(text string) Offer { return room("Heron Suite", text) }
	grades := []Offer{room("Standard King Room"), room("Deluxe King Room")}
	checkAll(t, []pair{
		{a: heron("Bed type: king"), b: heron("Bed type: queen"), want: Different, why: byBed},
		{a: heron("Bed type: king or queen"), b: heron("Bed type: king"), want: NotSure, why: byBed},
		{a: heron("Beds: 1 king"), b: heron("Beds: 2 twin"), want: Different, why: byBed},
		{a: heron("Maximum occupancy: 2"), b: heron("Maximum occupancy: 4"), want: Different, why: byGuests},
		{a: heron("View: sea"), b: heron("View: city"), want: NotSure, why: byView},
		{a: heron("Bathroom: private"), b: heron("Bathroom: shared"), want: Different, why: byUnit},
		{a: room("King Room", "Room category: Standard"), b: room("King Room", "Room category: Deluxe"), moreA: grades, want: Different, why: byGrade},
		{a: room("King Room", "Room category: Standard"), b: room("King Room", "Room category: Deluxe"), want: NotSure, why: byGrade},
	})
}

func TestOrBetweenValues(t *testing.T) {
	king := func(text string) Offer { return room("King Room", text) }
	for _, p := range []pair{
		{a: king("Sea view or garden view."), b: king("Sea view and garden view."), why: byView},
		{a: king("Balcony or terrace."), b: room("King Room with Balcony"), why: byFeature},
		{a: king("Private or shared bathroom."), b: king("Shared bathroom."), why: byUnit},
		{a: king("Smoking or non-smoking."), b: king("Non-smoking."), why: bySmoking},
		{a: room("Standard or Deluxe King Room"), b: room("Deluxe or Standard King Room"), why: byGrade},
		{a: king("A king bed or a comfortable fold-out couch."), b: king("A king bed."), why: byBed},
		{a: room("Heron Suite", "A king bed or queen."), b: room("Heron Suite", "A king bed."), why: byBed},
		{a: room("Heron Suite", "1 or 2 queen beds."), b: room("Heron Suite", "2 queen beds."), why: byBed},
		{a: Offer{Name: "King Room", Bed: "1 king bed, sea view or garden view"}, b: Offer{Name: "King Room", Bed: "1 king bed, sea view and garden view"}, why: byView},
	} {
		p.want = NotSure
		check(t, p)
	}
	check(t, pair{a: Offer{Name: "Deluxe King Room - Disability Access/Non-Smoking"}, b: room("Accessible Deluxe King Room, Non-Smoking"), want: Same, why: byName})
}

func TestSharedBedNoun(t *testing.T) {
	heron := func(text string) Offer { return room("Heron Suite", text) }
	checkAll(t, []pair{
		{a: heron("A king and a queen bed."), b: heron("A queen bed."), want: Different, why: byBed},
		{a: heron("A king and a queen bed."), b: heron("1 king bed and 1 queen bed."), want: Same, why: byName},
		{a: heron("This is a king room."), b: heron("This is a queen room."), want: Different, why: byBed},
		{a: heron("This double room has a desk."), b: heron("A king bed."), want: Same, why: byName},
		// Both "grand lit" and "queen" may be the same kind here.
		{a: heron("1 grand lit and 1 queen bed."), b: heron("1 king bed and 1 queen bed."), want: Different, why: byBed},
		{a: heron("1 grand lit and 1 queen bed."), b: heron("2 queen beds."), want: NotSure, why: byBed},
	})
}

func TestWhatAListProves(t *testing.T) {
	sea := room("Heron Suite", "Sea view.")
	checkAll(t, []pair{
		{a: sea, b: room("Heron Suite", "Sea and city view."), moreA: []Offer{room("Suite, sea and city view")}, want: NotSure, why: byView},
		{a: room("Standard Room"), b: room("Deluxe King Room"), moreA: []Offer{room("Deluxe Room")}, want: NotSure, why: byBed},
		{a: room("Standard King Room"), b: room("Deluxe King Room"), moreA: []Offer{room("Deluxe King")}, want: NotSure, why: byGrade},
	})
}

func TestNotAboutTheRoom(t *testing.T) {
	terrace := func(size string) Offer { return Offer{Name: "King Room, 12 m² terrace", Size: size} }
	king := func(text string) Offer { return Offer{Name: "King Room", Bed: "Sleeps 2", Size: "20 m2", Text: text} }
	checkAll(t, []pair{
		{a: terrace("30 m2"), b: terrace("45 m2"), want: Different, why: bySize},
		{a: terrace("30 m2"), b: terrace("31 m2"), want: Same, why: byName},
		{a: king("Some rooms measure 30 m2."), b: Offer{Name: "King Room", Size: "30 m2"}, want: Different, why: bySize},
		{a: king("Some rooms sleep 4."), b: Offer{Name: "King Room", Bed: "Sleeps 4"}, want: Different, why: byGuests},
		{a: room("King Room", "Sea view (partial)."), b: room("King Room", "Sea view."), want: NotSure, why: byView},
		{a: room("King Room, sea view (partial)"), b: room("King Room, sea view"), want: NotSure, why: byView},
		{a: room("King Room", "Sea view, partial city view."), b: room("King Room", "Sea view and partial city view."), want: Same, why: byPromise},
	})
}

func TestReviewedOffers(t *testing.T) {
	sea, city := Offer{Name: "Room, sea view", Bed: "1 King Bed"}, Offer{Name: "Room, city view", Bed: "1 King Bed"}
	checkAll(t, []pair{
		{a: room("Deluxe King Corner Suite"), b: room("Deluxe King Corner Room"), want: Different, why: byUnit},
		{a: Offer{Name: "Deluxe King Room", Bed: "1 king bed, non-smoking"}, b: Offer{Name: "Deluxe King Room", Bed: "1 king bed, smoking allowed"}, want: Different, why: bySmoking},
		// An extra bed one can ask for is a term.
		{a: room("Deluxe King Room", "Extra beds are available."), b: room("Deluxe King Room"), want: Same, why: byName},
		// A seller sells both views only if the other room has this bed.
		{a: sea, b: city, moreA: []Offer{room("Room, city view")}, want: NotSure, why: byView},
		{a: sea, b: city, moreA: []Offer{city}, want: Different, why: byView},
		// Sizes: of the room or of its balcony, small ones, spaced ranges, in names.
		{a: room("King Room", "The room is 20 m² and has a balcony."), b: room("King Room", "The room is 30 m² and has a balcony."), want: Different, why: bySize},
		{a: room("King Room", "This 20 m2 room has a balcony."), b: Offer{Name: "King Room", Size: "30 m2"}, want: Different, why: bySize},
		{a: room("King Room", "It has a balcony of 8 m2."), b: Offer{Name: "King Room", Size: "30 m2"}, want: Same, why: byPromise},
		{a: Offer{Name: "Capsule Single Room", Size: "3 m2"}, b: Offer{Name: "Capsule Single Room", Size: "8 m2"}, want: Different, why: bySize},
		{a: Offer{Name: "Deluxe King Room", Size: "20 - 24 m²"}, b: Offer{Name: "Deluxe King Room", Size: "18 m²"}, want: Same, why: byName},
		{a: room("Heron Suite, 20 m2"), b: room("Heron Suite, 22 m2", "Sea view."), want: NotSure, why: byView},
	})
	// An oversized room in a list may be the one that shares the name.
	check(t, pair{a: room("Heron Suite"), b: room("Heron Suite", "Sea view."), moreA: []Offer{room(strings.Repeat("Heron ", 1000))}, want: NotSure, why: byView})
}

func TestSizeOfASofaBed(t *testing.T) {
	want := fmt.Sprint(Read(Offer{Name: "Room", Bed: "1 Sofa Bed"}).beds)
	for _, bed := range []string{
		"1 King Size Sofa Bed", "1 King Sofa Bed", "1 Queen-Sized Sleeper Sofa", "1 Double Sofa Bed", "1 Single Sofa Bed",
		"1 Full Sofa Bed", "1 Sofa Bed King Size", "un sofá cama doble", "1 canapé-lit double", "1 divano letto matrimoniale",
	} {
		r := Read(Offer{Name: "Room", Bed: bed})
		if got := fmt.Sprint(r.beds); got != want {
			t.Errorf("%q: read %s, want %s", bed, got, want)
		}
	}
	check(t, pair{a: Offer{Name: "Deluxe Room", Bed: "1 King Size Sofa Bed"}, b: Offer{Name: "Deluxe Room", Bed: "1 King Bed"}, want: NotSure, why: byBed})
}

// Every pair of bed lines, with one, two and three sets to choose from.
func TestOrderDoesNotMatterForBeds(t *testing.T) {
	sets := []string{"1 king bed", "1 queen bed", "2 twin beds", "double", "1 king bed and 1 sofa bed", "1 sofa bed", "2 sofa beds", "1 king bed and 2 twin beds", "1 grand lit", "1 grand lit and 1 queen bed", "1 king bed and 1 queen bed", "futon"}
	var rooms []Room
	for i, a := range sets {
		rooms = append(rooms, Read(Offer{Name: "Heron Suite", Bed: a}))
		for j, b := range sets[:i] {
			rooms = append(rooms, Read(Offer{Name: "Heron Suite", Bed: a + " | " + b}))
			for _, c := range sets[:j] {
				rooms = append(rooms, Read(Offer{Name: "Heron Suite", Bed: a + " | " + b + " | " + c}))
			}
		}
	}
	for _, a := range rooms {
		for _, b := range rooms {
			got, why := Compare(a, b, []Room{a}, []Room{b})
			back, whyBack := Compare(b, a, []Room{b}, []Room{a})
			if got != back || why != whyBack {
				t.Fatalf("%v, %v: %s (%s) one way, %s (%s) the other", a.beds, b.beds, got, why, back, whyBack)
			}
		}
	}
}

// Twice the text may take about twice the work, whatever it says. Memory
// requests stand for work here: they do not depend on the machine.
func TestWorkGrowsWithTheText(t *testing.T) {
	work := func(o Offer) float64 { return testing.AllocsPerRun(1, func() { Read(o) }) }
	for _, piece := range []string{
		"dos camas ", "1 king bed or 1 queen bed. ", "1 king bed | 2 queen beds | 1 sofa bed | ", "king or queen bed, 2 twin beds. ",
		"sea and ", "sea view ", "20 to ", "no balcony and ", "deux lits ",
	} {
		half := strings.Repeat(piece, maxField/2/len(piece))
		for _, o := range [][2]Offer{{room("Suite", half), room("Suite", half+half)}, {{Bed: half}, {Bed: half + half}}} {
			if one, two := work(o[0]), work(o[1]); two > 3*one || two > 40*maxField {
				t.Errorf("%q: %v memory requests for %d bytes, %v for twice as many", piece, one, len(half), two)
			}
		}
	}
	// Three sentences, each with its own kind of bed and many numbers of it.
	choices := func(each int) (text string) {
		for _, kind := range []string{"king", "queen", "twin"} {
			for n := range each {
				text += fmt.Sprintf("%d %s bed | ", n+1, kind)
			}
			text += "1 " + kind + " bed. "
		}
		return text
	}
	if one, two := work(room("Suite", choices(20))), work(room("Suite", choices(40))); two > 3*one {
		t.Errorf("choices of beds multiply: %v memory requests, then %v", one, two)
	}
	if n := work(room("Suite", strings.Repeat("king bed ", maxField))); n > 2 {
		t.Errorf("an oversized text was read: %v memory requests", n)
	}
}

func TestDeniedNamesAndCapitalUnits(t *testing.T) {
	king := "Deluxe King Suite"
	for _, name := range []string{"Deluxe King Room (not a suite)", "King Suite (not Deluxe)"} {
		a, b := Read(Offer{Name: name}), Read(Offer{Name: king})
		if got, why := Compare(a, b, []Room{a}, []Room{b}); got == Same {
			t.Errorf("%q against %q: same (%s)", name, king, why)
		}
	}
	for _, size := range []string{"350 sq ft", "350 Sq. Ft.", "350 SQ. FT."} {
		a, b := Read(Offer{Name: king, Size: size}), Read(Offer{Name: king, Size: "250 sq ft"})
		if got, why := Compare(a, b, []Room{a}, []Room{b}); got != Different || why != "size" {
			t.Errorf("%s against 250 sq ft: %s (%s), want different by size", size, got, why)
		}
	}
}
