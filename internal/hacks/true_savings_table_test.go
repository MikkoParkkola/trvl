package hacks

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
	"github.com/MikkoParkkola/trvl/internal/models"
)

type fareRow struct {
	typ, file     string
	from, to, ret string
	flights       map[string][]models.FlightResult // every entry is needed
	ground        map[string][]models.GroundRoute  // per person
	total         float64                          // flights part
	groundEach    float64
	oneWay        bool // must return nothing on a return trip
}

func fareTable() []fareRow {
	type fm = map[string][]models.FlightResult
	type gm = map[string][]models.GroundRoute
	const d, r = tsOut, tsRet
	day := func(date string, airports ...string) func(float64) []models.FlightResult {
		return func(p float64) []models.FlightResult { return fly(p, date+"T16:00", date+"T19:00", airports...) }
	}
	early := func(p float64, date string) []models.GroundRoute { return ride(p, date+"T07:00", date+"T10:00") }
	night := ride(40, d+"T21:00", "2027-05-08T08:00")
	tallinn := fm{"TLL>CDG|" + d + "|": day(d, "TLL", "CDG")(200)}
	ferry := gm{"Helsinki>Tallinn|" + d: early(30, d)}
	return []fareRow{
		{typ: "throwaway", file: "throwaway.go", from: "HEL", to: "CDG", oneWay: true, total: 300,
			flights: fm{"HEL>CDG|" + d + "|2027-05-14": day(d, "HEL", "CDG")(300)}},
		{typ: "hidden_city", file: "hidden_city.go", from: "HEL", to: "AMS", oneWay: true, total: 210,
			flights: fm{"HEL>ARN|" + d + "|": day(d, "HEL", "AMS", "ARN")(210)}},
		{typ: "positioning", file: "positioning.go", from: "HEL", to: "CDG", oneWay: true, flights: tallinn, ground: ferry, total: 200, groundEach: 30},
		{typ: "ferry_positioning", file: "ferry_positioning.go", from: "HEL", to: "CDG", oneWay: true, flights: tallinn, ground: ferry, total: 200, groundEach: 30},
		{typ: "multimodal_positioning", file: "multimodal_positioning.go", from: "HEL", to: "CDG", oneWay: true, flights: tallinn, ground: ferry, total: 200, groundEach: 30},
		{typ: "multimodal_skip_flight", file: "multimodal_skip_flight.go", from: "HEL", to: "CDG", oneWay: true,
			ground: gm{"Helsinki>Paris|" + d: night}, groundEach: 40},
		{typ: "multimodal_open_jaw_ground", file: "multimodal_open_jaw_ground.go", from: "HEL", to: "SPU", oneWay: true, total: 100.5, groundEach: 12,
			flights: fm{"HEL>ZAG|" + d + "|": fly(100.5, d+"T06:00", d+"T09:00", "HEL", "ZAG")},
			ground:  gm{"Zagreb>Split|" + d: ride(12, d+"T13:00", d+"T18:00")}},
		{typ: "date_flex", file: "date_flex.go", from: "HEL", to: "CDG", total: 500,
			flights: fm{"HEL>CDG|2027-05-08|": day("2027-05-08", "HEL", "CDG")(500)}},
		{typ: "date_flex", file: "date_flex.go", from: "HEL", to: "CDG", ret: r, total: 510,
			flights: fm{"HEL>CDG|2027-05-06|2027-05-13": day("2027-05-06", "HEL", "CDG")(510)}},
		{typ: "tuesday_booking", file: "tuesday_booking.go", from: "HEL", to: "CDG", total: 520,
			flights: fm{"HEL>CDG|2027-05-11|": day("2027-05-11", "HEL", "CDG")(520)}},
		{typ: "tuesday_booking", file: "tuesday_booking.go", from: "HEL", to: "CDG", ret: r, total: 530,
			flights: fm{"HEL>CDG|2027-05-11|2027-05-18": day("2027-05-11", "HEL", "CDG")(530)}},
		{typ: "split", file: "split.go", from: "HEL", to: "CDG", ret: r, total: 450,
			flights: fm{"HEL>CDG|" + d + "|": day(d, "HEL", "CDG")(200), "CDG>HEL|" + r + "|": day(r, "CDG", "HEL")(250)}},
		{typ: "open_jaw", file: "open_jaw.go", from: "HEL", to: "AMS", ret: r, total: 300, groundEach: 20,
			flights: fm{"HEL>AMS|" + d + "|": day(d, "HEL", "AMS")(200), "BRU>HEL|" + r + "|": day(r, "BRU", "HEL")(100)},
			ground:  gm{"Amsterdam>Brussels|" + r: early(20, r)}},
		{typ: "multimodal_return_split", file: "multimodal_return_split.go", from: "HEL", to: "PRG", ret: r, total: 200, groundEach: 50,
			flights: fm{"HEL>PRG|" + d + "|": day(d, "HEL", "PRG")(200)},
			ground:  gm{"Prague>Helsinki|" + r: early(50, r)}},
		{typ: "multimodal_return_split", file: "multimodal_return_split.go", from: "HEL", to: "PRG", ret: r, total: 210, groundEach: 50,
			flights: fm{"PRG>HEL|" + r + "|": day(r, "PRG", "HEL")(210)},
			ground:  gm{"Helsinki>Prague|" + d: early(50, d)}},
		{typ: "back_to_back", file: "back_to_back.go", from: "HEL", to: "CDG", ret: r, total: 320,
			flights: fm{"HEL>CDG|" + d + "|2027-05-21": day(d, "HEL", "CDG")(150), "CDG>HEL|" + r + "|2027-05-28": day(r, "CDG", "HEL")(170)}},
		{typ: "rail_fly_arbitrage", file: "rail_fly.go", from: "AMS", to: "HEL", total: 300,
			flights: fm{"AMS>HEL|" + d + "|": day(d, "AMS", "HEL")(990), "ZWE>HEL|" + d + "|": day(d, "ZWE", "HEL")(300)}},
		{typ: "rail_fly_arbitrage", file: "rail_fly.go", from: "BRU", to: "HEL", ret: r, total: 300, groundEach: 2 * 25,
			flights: fm{"BRU>HEL|" + d + "|" + r: day(d, "BRU", "HEL")(990), "ZYR>HEL|" + d + "|" + r: day(d, "ZYR", "HEL")(300)},
			ground:  gm{"Brussels-Midi>AMS|" + d: early(25, d), "Brussels-Midi>CDG|" + d: early(25, d)}},
	}
}

// without copies m minus one key, so a row can lose any one part.
func without[V any](m map[string]V, key string) map[string]V {
	out := map[string]V{}
	for k, v := range m {
		if k != key {
			out[k] = v
		}
	}
	return out
}

// 5. Old behaviour caught: prices were never stated, ground fares were counted
// for one person, fixed ground costs stood in for missing fares, and one-way
// prices were offered to return travellers.
func TestTrueSavings_EveryPricedDetectorSumsItsParts(t *testing.T) {
	for _, row := range fareTable() {
		run := func(party int, ret string, fl map[string][]models.FlightResult, gr map[string][]models.GroundRoute) []Hack {
			m := &fakeMarket{flights: fl, ground: gr}
			in := m.input(row.from, row.to, ret, 1000)
			in.Search = flights.SearchOptions{Adults: party}
			var priced []Hack
			for _, h := range detectType(t, in, row.typ) {
				if h.Price != 0 || h.Savings != 0 {
					priced = append(priced, h)
				}
			}
			return priced
		}
		name := row.typ + " " + row.from + ">" + row.to + " " + row.ret
		for _, party := range []int{1, 3} {
			want := row.total + float64(party)*row.groundEach
			hs := run(party, row.ret, row.flights, row.ground)
			if len(hs) != 1 {
				t.Errorf("%s, party %d: %d offers, want 1", name, party, len(hs))
				continue
			}
			if math.Abs(hs[0].Price-want) > 0.001 || math.Abs(hs[0].Savings-(1000-want)) > 0.001 {
				t.Errorf("%s, party %d: price %v savings %v, want %v and %v", name, party, hs[0].Price, hs[0].Savings, want, 1000-want)
			}
		}
		for k := range row.flights {
			if hs := run(1, row.ret, without(row.flights, k), row.ground); len(hs) != 0 {
				t.Errorf("%s: offered without flight %s: %+v", name, k, hs)
			}
		}
		noGround := row.ground
		for k := range row.ground {
			noGround = without(noGround, k)
		}
		if row.ground != nil {
			if hs := run(1, row.ret, row.flights, noGround); len(hs) != 0 {
				t.Errorf("%s: offered without a ground fare: %+v", name, hs)
			}
		}
		if row.oneWay {
			if hs := run(1, tsRet, row.flights, row.ground); len(hs) != 0 {
				t.Errorf("%s: one-way price offered on a return trip: %+v", name, hs)
			}
		}
	}
}

// 5, second check: a file that sets a hack's Price must have a row above.
// flight_combo.go is not in the roster and has its own test.
func TestTrueSavings_TableCoversEveryPricedDetector(t *testing.T) {
	covered := map[string]bool{"flight_combo.go": true}
	for _, row := range fareTable() {
		covered[row.file] = true
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	sets := map[string]bool{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				for _, el := range n.Elts {
					kv, ok := el.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "Price" && hasKey(n, "Steps") && hasKey(n, "Type") && !hasKey(n, "NaivePrice") {
						sets[e.Name()] = true
					}
				}
			case *ast.AssignStmt:
				for _, l := range n.Lhs {
					if s, ok := l.(*ast.SelectorExpr); ok && s.Sel.Name == "Price" {
						sets[e.Name()] = true
					}
				}
			}
			return true
		})
	}
	if len(sets) < 14 {
		t.Errorf("only %d files set a price: %v", len(sets), sets)
	}
	for name := range sets {
		if !covered[name] {
			t.Errorf("%s sets Price but has no row in fareTable", name)
		}
	}
}

func hasKey(c *ast.CompositeLit, name string) bool {
	for _, el := range c.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			if k, ok := kv.Key.(*ast.Ident); ok && k.Name == name {
				return true
			}
		}
	}
	return false
}

func TestTrueSavings_FlightComboStatesItsPrice(t *testing.T) {
	m := &fakeMarket{flights: map[string][]models.FlightResult{
		"HEL>CDG|" + tsOut + "|" + tsRet: fly(600, tsOut+"T08:00", tsOut+"T11:00", "HEL", "CDG"),
		"HEL>CDG|" + tsOut + "|":         fly(200, tsOut+"T08:00", tsOut+"T11:00", "HEL", "CDG"),
		"CDG>HEL|" + tsRet + "|":         fly(210, tsRet+"T08:00", tsRet+"T11:00", "CDG", "HEL"),
	}}
	hs := DetectFlightCombo(context.Background(), FlightComboInput{Origin: "HEL", Destination: "CDG", DepartDate: tsOut, ReturnDate: tsRet,
		Currency: "EUR", SearchOverride: m.input("HEL", "CDG", "", 0).SearchOverride})
	if len(hs) != 1 || hs[0].Price != 410 || strings.Contains(hs[0].Description, "190") {
		t.Fatalf("got %+v, want one offer at 410 without the saving in its text", hs)
	}
}
