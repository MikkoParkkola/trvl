package roommatch

import (
	"reflect"
	"strings"
	"testing"
)

// room is a name, optionally followed by the seller's text.
func room(name string, text ...string) Offer {
	return Offer{Name: name, Text: strings.Join(text, " ")}
}

type pair struct {
	a, b         Offer
	moreA, moreB []Offer // what else each seller lists
	want         Answer
	why          Reason
}

func readAll(first Offer, more []Offer) []Room {
	rooms := []Room{Read(first)}
	for _, o := range more {
		rooms = append(rooms, Read(o))
	}
	return rooms
}

// check compares both ways round: the answer may not depend on the order.
func check(t *testing.T, p pair) {
	t.Helper()
	a, b := readAll(p.a, p.moreA), readAll(p.b, p.moreB)
	if got, why := Compare(a[0], b[0], a, b); got != p.want || why != p.why {
		t.Errorf("%+v\n%+v\ngot %s (%s), want %s (%s)", p.a, p.b, got, why, p.want, p.why)
	}
	if got, why := Compare(b[0], a[0], b, a); got != p.want || why != p.why {
		t.Errorf("swapped: %+v\n%+v\ngot %s (%s), want %s (%s)", p.b, p.a, got, why, p.want, p.why)
	}
}

func checkAll(t *testing.T, pairs []pair) {
	t.Helper()
	for _, p := range pairs {
		check(t, p)
	}
}

// The table of docs/room-matching.md, row by row.
func TestDefinitionTable(t *testing.T) {
	checkAll(t, []pair{
		{a: room("Deluxe King Room"), b: room("King Room, Deluxe"), want: Same, why: byName},
		{a: room("Deluxe Room, 1 king bed"), b: room("Deluxe Room, 2 single beds"), want: Different, why: byBed},
		{a: room("Deluxe King"), b: room("Deluxe King, city view"), want: NotSure, why: byView},
		{a: room("Ganga View Room"), b: room("Ganga View Room", "It has king or twin beds."), want: Same, why: byName},
		{a: room("Superior Room"), b: room("Superior Room", "With a city view."), moreB: []Offer{room("Superior City View")}, want: NotSure, why: byView},
		{a: room("King Room, city view"), b: room("King Room with balcony, city view"), want: NotSure, why: byFeature},
		{a: room("Garden Suite, no smoking"), b: room("Garden Suite"), want: NotSure, why: bySmoking},
		{a: room("Garden Suite", "There is a king bed."), b: room("Garden Suite", "There are twin beds."), want: Different, why: byBed},
		{a: room("Double Room"), b: room("Double Room, private bathroom"), want: NotSure, why: byUnit},
		{a: room("Deluxe Double or Twin"), b: room("Deluxe Twin"), want: NotSure, why: byBed},
		{a: room("Standard Double"), b: room("Deluxe Double"), moreB: []Offer{room("Standard Double")}, want: Different, why: byGrade},
		{a: room("Standard Double"), b: room("Classic Double"), want: NotSure, why: byGrade},
		{a: room("Superior Twin"), b: room("Accessible Superior Twin"), want: NotSure, why: byAccess},
		{a: room("Double, 20 m²"), b: room("Double, 22.1 m²"), want: Same, why: byPromise},
		{a: room("Double Room, breakfast included"), b: room("Double Room"), want: Same, why: byPromise},
	})
}

func TestOneName(t *testing.T) {
	checkAll(t, []pair{
		// A sofa bed, a view and a bathroom only one seller mentions are ignored.
		{a: room("Heron Suite"), b: room("Heron Suite", "It has a king bed and a sofa bed, a sea view and a private bathroom."), want: Same, why: byName},
		{a: room("Heron Suite", "With a king bed."), b: room("Suite (Heron)", "With a king bed and a sofa bed."), want: Same, why: byName},
		{a: room("The Heron Suites"), b: room("HERON suite - with breakfast"), want: Same, why: byName},
		{a: room("The Captain's Loft & Deck"), b: room("Captains Loft/Deck", "A sea view!"), want: Same, why: byName},
		{a: room("Heron"), b: room("Heron Room", "A queen-sized bed."), want: Same, why: byName},
		// Contradictions still count.
		{a: room("Heron Suite", "Sea view."), b: room("Heron Suite", "City view."), want: NotSure, why: byView},
		// Limit 1: a unit or a bed is not a name.
		{a: room("Studio Suite"), b: room("Studio Suite", "With a king bed."), want: NotSure, why: byBed},
		{a: room("1 King Bed"), b: room("1 King Bed", "With a sea view."), want: NotSure, why: byView},
		// Limit 2: another room holds the name, in either list.
		{a: room("Heron Suite"), b: room("Heron Suite", "Sea view."), moreA: []Offer{room("Heron Suite with Terrace")}, want: NotSure, why: byView},
		{a: room("Heron Suite"), b: room("Heron Suite", "Sea view."), moreB: []Offer{{Name: "Heron Suite", Bed: "2 Twin Beds"}}, want: NotSure, why: byView},
		{a: room("Heron Suite"), b: room("Heron Suite", "Sea view."), moreA: []Offer{room("Egret Suite")}, want: Same, why: byName},
		// Limit 3: accessibility and smoking count.
		{a: room("Heron Suite"), b: room("Heron Suite", "It has a roll-in shower."), want: NotSure, why: byAccess},
		{a: room("Heron Suite"), b: room("Heron Suite", "This is a non-smoking room."), want: NotSure, why: bySmoking},
		// Limit 4: only silence is ignored.
		{a: room("Heron Suite", "With a king bed."), b: room("Heron Suite", "The bed type cannot be guaranteed."), want: NotSure, why: byBed},
		{a: room("Heron Suite", "With a sea view."), b: room("Heron Suite", "A view is not guaranteed."), want: NotSure, why: byView},
		{a: room("Heron Suite"), b: room("Heron Suite", "The bed type cannot be guaranteed."), want: Same, why: byName},
		// The bed is part of the name.
		{a: room("Superior King"), b: room("Superior", "With a sea view."), want: NotSure, why: byBed},
	})
}

func TestBeds(t *testing.T) {
	line := func(bed string) Offer { return Offer{Name: "Deluxe Room", Bed: bed} }
	for _, c := range []struct {
		a, b string
		want Answer
	}{
		{"1 King Bed", "King Bed", Same},
		{"1 King Bed", "1 Queen Bed", Different},
		{"1 King Bed", "2 King Beds", Different},
		{"1 Double Bed", "2 Double Beds", Different},
		{"Double", "2 Double Beds", NotSure},
		{"King Beds", "2 King Beds", NotSure},
		{"Twin", "2 Single Beds", Same},
		{"1 Twin Bed", "2 Twin Beds", Different},
		{"1 King Bed", "1 King Bed and 1 Double Sofa Bed", NotSure},
		{"1 King Bed | 2 Twin Beds | Sleeps 2", "2 Twin Beds or 1 King Bed", Same},
		{"1 King Bed | 2 Twin Beds", "1 King Bed", NotSure},
		{"1 King Bed | 2 Twin Beds", "1 Queen Bed", Different},
		{"Double or Twin", "Double or Queen", NotSure},
		{"1 King Bed and 2 Twin Beds", "2 Queen Beds", Different},
		{"1 King Bed | 1 Double Sofa Bed", "1 King Bed and 1 Sofa Bed", Same},
		{"1 King Bed", "1 King Bed and 2 Twin Beds", Different},
		{"1 King Bed", "1 Sofa Bed", NotSure},
		{"1 King Bed", "Futon", NotSure},
		{"1 King Bed", "", NotSure},
	} {
		why := byBed
		if c.want == Same {
			why = byPromise
		}
		// A second Deluxe Room keeps the one-name rule out of it.
		more := []Offer{room("Deluxe Room, Terrace")}
		check(t, pair{a: line(c.a), b: line(c.b), moreA: more, want: c.want, why: why})
	}
	checkAll(t, []pair{
		{a: room("Queen Room with Two Queen Beds"), b: room("Room, 2 Queen Beds"), want: Same, why: byPromise},
		{a: Offer{Name: "Double Queen Room", Bed: "2 Queen Beds"}, b: room("Room, 2 Queen Beds"), want: NotSure, why: byBed},
		{a: room("Deluxe King Room", "This double room has a desk."), b: room("Deluxe Room, 1 King Bed"), want: Same, why: byName},
		{a: room("Deluxe King Room", "Extra beds are available on request."), b: room("Deluxe Room, 1 King Bed"), want: Same, why: byName},
	})
}

func TestBedsInWords(t *testing.T) {
	suite := func(text string) Offer { return room("Deluxe Suite", text) }
	checkAll(t, []pair{
		// Two sentences, two bedrooms.
		{a: suite("One bedroom has a king bed. The other has two twin beds."), b: suite("1 king bed and 2 twin beds"), want: Same, why: byName},
		{a: suite("One bedroom has a king bed. The other has two twin beds."), b: suite("1 king bed & 1 queen bed"), want: Different, why: byBed},
		{a: suite("One bedroom has 1 king bed. The other has 2 king beds."), b: suite("1 king bed"), want: NotSure, why: byBed},
		{a: suite("A king or queen bed."), b: suite("1 king bed"), want: NotSure, why: byBed},
		{a: suite("A king or queen bed."), b: suite("2 twin beds"), want: Different, why: byBed},
		{a: suite("A suite with no sofa bed."), b: suite("A sofa bed."), want: Same, why: byName},
		// "Grand lit" may be a queen bed or another double one, but no king.
		{a: suite("1 grand lit"), b: suite("1 queen bed"), want: NotSure, why: byBed},
		{a: suite("1 grand lit"), b: suite("1 king bed"), want: Different, why: byBed},
		{a: suite("1 grand lit"), b: suite("Un grand lit"), want: Same, why: byName},
	})
}

// "Dos camas" alone is a twin room, but the word after it may name the bed.
func TestTheKindAfterTheNumberOfBeds(t *testing.T) {
	const singles, doubles, either = "2 single beds", "2 double beds", "1 double bed or 2 single beds"
	for _, c := range []struct{ words, english string }{
		{"dos camas individuales", singles},
		{"2 camas individuales", singles},
		{"dos camas dobles", doubles},
		{"2 camas dobles", doubles},
		{"dos camas de matrimonio", doubles},
		{"dos camas queen", "2 queen beds"},
		{"una cama doble o dos camas individuales", either},
		{"1 cama doble o 2 camas individuales", either},

		{"deux lits simples", singles},
		{"deux lits jumeaux", singles},
		{"deux lits une place", singles},
		{"2 lits simples", singles},
		{"deux lits doubles", doubles},
		{"deux lits deux places", doubles},
		{"2 lits doubles", doubles},
		{"deux lits king size", "2 king beds"},
		{"un lit double ou deux lits simples", either},
		{"1 lit double ou 2 lits simples", either},

		{"due letti singoli", singles},
		{"2 letti singoli", singles},
		{"due letti matrimoniali", doubles},
		{"2 letti matrimoniali", doubles},
		{"un letto matrimoniale o due letti singoli", either},
		{"1 letto matrimoniale o 2 letti singoli", either},

		{"twee eenpersoonsbedden", singles},
		{"2 eenpersoonsbedden", singles},
		{"twee tweepersoonsbedden", doubles},
		{"twee bedden queensize", "2 queen beds"},
		{"een tweepersoonsbed of twee eenpersoonsbedden", either},
		{"1 tweepersoonsbed of 2 eenpersoonsbedden", either},

		{"ein Doppelbett oder zwei Einzelbetten", either},
		{"uma cama de casal ou duas camas de solteiro", either},
		{"duas camas de casal", doubles},
		{"yksi parisänky tai kaksi yhden hengen sänkyä", either},
		{"en dubbelsäng eller två enkelsängar", either},

		// A phrase that already names the bed keeps its last word.
		{"un sofá cama individual", "1 sofa bed"},
		{"un canapé-lit 1 place", "1 sofa bed"},
	} {
		want := Read(room("Suite", c.english)).beds
		for _, o := range []Offer{room("Suite", c.words), {Name: "Suite, " + c.words}, {Name: "Suite", Bed: c.words}} {
			if got := Read(o).beds; len(want) == 0 || !reflect.DeepEqual(got, want) {
				t.Errorf("%+v: read %v, want %v", o, got, want)
			}
		}
	}
	for _, words := range []string{"dos camas", "deux lits", "due letti", "twee bedden"} {
		check(t, pair{a: room("Superior, " + words), b: room("Superior Twin"), want: Same, why: byName})
		if got := Read(room("Suite", "Con "+words+".")).beds; got != nil {
			t.Errorf("%q in a text names no kind of bed, read %v", words, got)
		}
	}
	// In English "of" is no choice.
	check(t, pair{a: room("Suite", "A king bed with a view of the park and 2 single beds."), b: room("Suite", "1 king bed and 2 single beds, park view."), want: Same, why: byPromise})
}

func TestOtherFacts(t *testing.T) {
	both := []Offer{room("King Room, sea view"), room("King Room, city view")}
	checkAll(t, []pair{
		// View.
		{a: both[0], b: both[1], moreA: both, want: Different, why: byView},
		{a: both[0], b: both[1], want: NotSure, why: byView},
		{a: both[0], b: both[1], moreA: []Offer{room("Twin Room, city view")}, want: NotSure, why: byView},
		{a: both[0], b: room("King Room, partial sea view"), want: NotSure, why: byView},
		{a: both[0], b: room("King Room, no window"), want: Different, why: byView},
		{a: both[0], b: room("King Room", "Overlooking the sea."), want: Same, why: byPromise},
		{a: room("King Room", "Garden and sea views."), b: room("King Room", "A view of the sea and the garden."), want: Same, why: byPromise},
		{a: room("King Room", "No sea view."), b: room("King Room", "Sea view."), want: NotSure, why: byView},
		{a: room("King Room", "Views of Mount Heron."), b: room("King Room"), want: NotSure, why: byView},
		// Kind of unit, bedrooms, bathroom.
		{a: room("Deluxe King Room"), b: room("Deluxe King Suite"), want: Different, why: byUnit},
		{a: room("Deluxe King"), b: room("Deluxe King Suite"), want: NotSure, why: byUnit},
		{a: room("Deluxe King Room", "This apartment has a desk."), b: room("Deluxe King Room"), want: NotSure, why: byUnit},
		{a: room("Deluxe King", "This suite has a desk."), b: room("Deluxe King Room"), want: Different, why: byUnit},
		{a: room("Queen Studio"), b: room("Queen Studio Suite"), want: NotSure, why: byUnit},
		{a: room("King Suite, 1 Bedroom"), b: room("Two-Bedroom King Suite"), want: Different, why: byUnit},
		{a: room("King Suite"), b: room("One Bedroom King Suite"), want: NotSure, why: byUnit},
		{a: room("Twin Room, shared bathroom"), b: room("Twin Room, private bathroom"), want: Different, why: byUnit},
		{a: room("Bed in 6-bed mixed dormitory"), b: room("Twin Room"), want: Different, why: byUnit},
		// Grade.
		{a: room("Club Deluxe King"), b: room("Deluxe King"), moreA: []Offer{room("Deluxe King")}, want: Different, why: byGrade},
		{a: room("Club Deluxe King"), b: room("Deluxe King"), want: NotSure, why: byGrade},
		{a: room("Deluxe King"), b: room("King"), want: NotSure, why: byGrade},
		// Accessibility and smoking.
		{a: room("Accessible King Room"), b: room("King Room - Disability Access"), want: Same, why: byPromise},
		{a: room("Accessible King Room, roll-in shower"), b: room("Accessible King Room"), want: NotSure, why: byAccess},
		{a: room("Accessible King Room"), b: room("King Room", "It is not wheelchair accessible."), want: Different, why: byAccess},
		{a: room("King Room, Smoking"), b: room("King Room, Non-Smoking"), want: Different, why: bySmoking},
		{a: room("King Room, NonSmoking"), b: room("Room, 1 King Bed, No Smoking"), want: Same, why: byPromise},
		{a: room("Heron Room, Non-Smoking"), b: room("Heron Room, Non-Smoking", "Smoking preferences are not guaranteed."), want: NotSure, why: bySmoking},
		{a: room("Accessible King Room"), b: room("Accessible King Room", "An accessible room is not guaranteed."), want: NotSure, why: byAccess},
		// Guests.
		{a: room("Deluxe Triple Room"), b: room("Deluxe Quadruple Room"), want: Different, why: byGuests},
		{a: Offer{Name: "King Room", Bed: "Sleeps 2"}, b: Offer{Name: "King Room", Bed: "Sleeps 4"}, want: Different, why: byGuests},
		{a: room("King Room for 2 persons"), b: Offer{Name: "King Room", Bed: "Sleeps 4"}, want: Same, why: byPromise},
	})
}

func TestFeatures(t *testing.T) {
	plain, named := room("King Room"), room("King Room with Balcony")
	checkAll(t, []pair{
		{a: named, b: plain, want: NotSure, why: byFeature},
		{a: named, b: room("King Room", "It has a balcony."), want: Same, why: byPromise},
		{a: named, b: room("King Room", "It does not have a balcony."), want: Different, why: byFeature},
		{a: named, b: room("King Room", "Some rooms have a balcony."), want: NotSure, why: byFeature},
		{a: named, b: room("King Room", "A balcony is not guaranteed."), want: NotSure, why: byFeature},
		// In the text alone a feature separates only when the other denies it.
		{a: room("King Room", "It has a fireplace."), b: plain, want: Same, why: byPromise},
		{a: room("King Room", "It has a fireplace."), b: room("King Room without fireplace"), want: Different, why: byFeature},
		{a: room("King Room, Jacuzzi"), b: room("King Room with whirlpool"), want: Same, why: byPromise},
		{a: room("Corner King Room"), b: plain, want: NotSure, why: byFeature},
	})
}

func TestSize(t *testing.T) {
	size := func(s string) Offer { return Offer{Name: "Deluxe King Room", Size: s} }
	for _, c := range []struct {
		a, b string
		want Answer
	}{
		// The answer does not carry over from one pair to the next.
		{"20 m2", "22 m2", Same},
		{"22 m2", "24 m2", Same},
		{"20 m2", "24 m2", Different},
		{"18 m2", "20 m2", Same}, // exactly a tenth
		{"30 sqm", "323 sq ft", Same},
		{"100 m²", "1,076 square feet", Same},
		{"20-24 m2", "26 m2", Same},
		{"20 to 24 m2", "30-35 m2", Different},
		{"0 sq ft", "30 m2", Same},
		{"", "30 m2", Same},
	} {
		why := byName
		if c.want == Different {
			why = bySize
		}
		check(t, pair{a: size(c.a), b: size(c.b), want: c.want, why: why})
	}
	// A terrace has a size of its own.
	check(t, pair{a: size("30 m2"), b: room("Deluxe King Room", "The terrace measures 12 sqm."), want: Same, why: byName})
}

func TestLanguages(t *testing.T) {
	english := room("Superior Room, 2 Single Beds, Sea View, Non-Smoking")
	for _, name := range []string{
		"Chambre Supérieure, 2 lits simples, vue sur la mer, non-fumeurs",
		"Superior Zimmer, 2 Einzelbetten, Meerblick, Nichtraucher",
		"Superior kamer, 2 eenpersoonsbedden, uitzicht op zee, rookvrij",
		"Habitación Superior, 2 camas individuales, vistas al mar, no fumadores",
		"Camera Superior, 2 letti singoli, vista mare, non fumatori",
		"Superior-huone, 2 yhden hengen sänkyä, merinäköala, savuton",
		"Quarto Superior, 2 camas de solteiro, vista para o mar, não fumantes",
		"Superior rum, 2 enkelsängar, havsutsikt, rökfritt",
	} {
		check(t, pair{a: english, b: room(name), want: Same, why: byName})
	}
	for _, name := range []string{"Doppelzimmer", "Tweepersoonskamer", "Chambre double", "Habitación doble", "Camera doppia", "Kahden hengen huone", "Quarto duplo", "Dubbelrum"} {
		check(t, pair{a: room("Double Room"), b: room(name), want: Same, why: byPromise})
	}
}

func TestOneOfferAgainstItself(t *testing.T) {
	king := room("Deluxe King Room")
	checkAll(t, []pair{
		{a: Offer{Name: "Deluxe King Room", Bed: "2 Twin Beds"}, b: king, want: NotSure, why: byBed},
		{a: Offer{Name: "Deluxe King Room", Bed: "1 King Bed"}, b: king, want: Same, why: byName},
		{a: room("Deluxe King Room", "Choose a king or two twin beds."), b: king, want: Same, why: byName},
		{a: room("Deluxe King Room, Non-Smoking", "Smoking is allowed."), b: room("Deluxe King Room, Non-Smoking"), want: NotSure, why: bySmoking},
		{a: room("Deluxe King Room", "Private bathroom. The shared bathroom is down the hall."), b: king, want: NotSure, why: byUnit},
	})
}

func TestNothingToStandOn(t *testing.T) {
	check(t, pair{a: room("Room"), b: room("Room"), want: NotSure, why: byNothing})
	check(t, pair{a: room(""), b: room(""), want: NotSure, why: byNothing})
	check(t, pair{a: room("Triple Room"), b: room("Room, triple"), want: NotSure, why: byNothing})
}

// Without lists the one-name rule and "sells both" have nothing to work on.
func TestUnknownLists(t *testing.T) {
	for _, c := range []struct {
		a, b Offer
		want Answer
		why  Reason
	}{
		{room("Heron Suite"), room("Heron Suite", "With a king bed."), NotSure, byBed},
		{room("Heron Suite"), room("Heron Suite"), NotSure, byNothing},
		{room("Deluxe King"), room("Superior King"), NotSure, byGrade},
		{room("Deluxe King"), room("King Room, Deluxe"), Same, byPromise},
	} {
		if got, why := Compare(Read(c.a), Read(c.b), nil, nil); got != c.want || why != c.why {
			t.Errorf("%v, %v: got %s (%s), want %s (%s)", c.a, c.b, got, why, c.want, c.why)
		}
	}
}

func TestLongFieldIsNeverCut(t *testing.T) {
	long := strings.Repeat("Pleasant and quiet. ", 220) + "There are twin beds."
	check(t, pair{a: room("Deluxe King Room"), b: room("Deluxe King Room", long), want: NotSure, why: byLength})
}

var sampleOffers = []Offer{
	room("Deluxe King Room"), room("Deluxe King Room, City View"), room("Deluxe Room, 2 Twin Beds", "It has a balcony."),
	{Name: "Superior Double or Twin", Size: "20 m2"}, room("Heron Suite"), room("Heron Suite", "King bed, sea view, 40 m2."),
	room("Accessible King Room, Non-Smoking"), {Name: "Studio", Bed: "1 Queen Bed | Sleeps 3"}, room("Standard King Room with Terrace"),
	room("Apartment, 2 Bedrooms"), room("Club King Room", "The bed type is not guaranteed."), room("Room"),
	room("Superior King, sea view"), room("Superior King, city view", "No balcony."), room("Triple Room, shared bathroom"),
}

func TestOrderDoesNotMatter(t *testing.T) {
	for i, a := range sampleOffers {
		for j, b := range sampleOffers {
			la, lb := readAll(a, sampleOffers[:j]), readAll(b, sampleOffers[i:])
			got, why := Compare(la[0], lb[0], la, lb)
			back, whyBack := Compare(lb[0], la[0], lb, la)
			if got != back || why != whyBack {
				t.Errorf("%v, %v: %s (%s) one way, %s (%s) the other", a, b, got, why, back, whyBack)
			}
		}
	}
}

// What the matcher cannot read may be what tells the rooms apart.
func TestUnknownWordOnOneSideIsNeverSame(t *testing.T) {
	for _, word := range []string{"Zephyr", "東館", "ปีกเหนือ", "7", "B", "A"} {
		for _, a := range sampleOffers {
			b := a
			b.Name += " " + word
			ra, rb := readAll(a, nil), readAll(b, nil)
			if got, why := Compare(ra[0], rb[0], ra, rb); got != NotSure || why == "" {
				t.Errorf("%v against %v: %s (%s)", a, b, got, why)
			}
		}
	}
	check(t, pair{a: room("Deluxe King Room"), b: room("Deluxe King Room, Annex"), want: NotSure, why: byWords})
	check(t, pair{a: room("Heron"), b: room("Heron, Annex, view not guaranteed"), want: NotSure, why: byWords})
}

// A phrase listed twice would be read by whichever line comes last.
func TestEachPhraseIsListedOnce(t *testing.T) {
	seen := map[string]entry{}
	for _, line := range lexicon {
		for _, phrase := range strings.Split(line.phrases, ", ") {
			var words []string
			for _, w := range split(phrase) {
				words = append(words, w.word)
			}
			key, e := strings.Join(words, " "), entry{line.class, line.value}
			if old, ok := seen[key]; ok && old != e {
				t.Errorf("%q is listed as %v and %v", phrase, old, e)
			}
			seen[key] = e
		}
	}
}

func BenchmarkReadAndCompare(b *testing.B) {
	first := Offer{Name: "Deluxe King Room, City View", Bed: "1 King Bed | Sleeps 3", Size: "350 sq ft",
		Text: strings.Repeat("A quiet room with a desk, a large bathroom and views of the city. ", 8)}
	second := room("Deluxe Room, 1 King Bed, City View")
	b.ReportAllocs()
	for b.Loop() {
		x, y := Read(first), Read(second)
		Compare(x, y, []Room{x}, []Room{y})
	}
}
