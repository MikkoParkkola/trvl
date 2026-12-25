package hacks

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/MikkoParkkola/trvl/internal/flights"
)

var printedAmount = regexp.MustCompile(`\b\d+\b`)

// The parts a text prints add up to the price beside them. Ground fares were
// printed for one person next to a total for everybody.
func TestTrueSavings_PrintedPartsAddUpForAParty(t *testing.T) {
	const all = " for all 2 travellers"
	for _, row := range fareTable() {
		if row.ground == nil {
			continue
		}
		m := &fakeMarket{flights: row.flights, ground: row.ground}
		in := m.input(row.from, row.to, row.ret, 1000)
		in.Search = flights.SearchOptions{Adults: 2}
		for _, h := range detectType(t, in, row.typ) {
			if h.Price == 0 {
				continue
			}
			text := h.Description + "\n" + strings.Join(h.Steps, "\n")
			if !strings.Contains(text, all) || strings.Contains(text, "per person") {
				t.Errorf("%s: ground fare is not the party's:\n%s", row.typ, text)
			}
			parts, _, isSum := strings.Cut(h.Description, " = ")
			if !isSum || h.Bundle != nil {
				continue // the text gives a total only
			}
			sum := 0.0
			for _, n := range printedAmount.FindAllString(strings.ReplaceAll(parts, all, ""), -1) {
				v, _ := strconv.ParseFloat(n, 64)
				sum += v
			}
			if math.Abs(sum-h.Price) > 0.5 { // whole units are printed
				t.Errorf("%s: printed parts add up to %v, price is %v: %s", row.typ, sum, h.Price, h.Description)
			}
		}
	}
}
