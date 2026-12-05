package pricesignal

import "testing"

// When both tercile cuts coincide (a flat history), a quote at that price is
// neither cheaper nor dearer than usual: typical, not low/buy.
func TestFlatHistoryQuoteAtThePriceIsTypical(t *testing.T) {
	flat := []float64{100, 100, 100, 100, 100, 100, 100, 100, 100, 100}
	cases := []struct {
		quote   float64
		band    Band
		verdict Verdict
	}{
		{100, BandTypical, VerdictNeutral},
		{90, BandLow, VerdictBuy},
		{110, BandHigh, VerdictWait},
	}
	for _, c := range cases {
		p := Compute(flat, c.quote, 0)
		if p.Band != c.band || p.Verdict != c.verdict {
			t.Errorf("quote %v over flat 100s = %s/%s, want %s/%s", c.quote, p.Band, p.Verdict, c.band, c.verdict)
		}
	}
	// A spread history keeps its bands (cuts at 130 and 160 for 100..190).
	spread := []float64{100, 110, 120, 130, 140, 150, 160, 170, 180, 190}
	for quote, want := range map[float64]Band{120: BandLow, 145: BandTypical, 175: BandHigh} {
		if p := Compute(spread, quote, 0); p.Band != want {
			t.Errorf("quote %v over 100..190 = %s, want %s", quote, p.Band, want)
		}
	}
	// Mostly flat: both cuts land between equal neighbours (100), so they
	// coincide and a quote at 100 is typical on every architecture.
	nearFlat := []float64{100, 100, 100, 100, 100, 100, 100, 100, 100, 101}
	if p := Compute(nearFlat, 100, 0); p.Band != BandTypical {
		t.Errorf("quote 100 over nine 100s and a 101 = %s, want typical", p.Band)
	}
}

// Equal neighbours at a fractional position must come back exactly:
// 0.1*0.7 + 0.1*0.3 is 0.09999999999999999 in float64 on any processor.
func TestQuantileEqualNeighboursAreExact(t *testing.T) {
	if got := quantile([]float64{0.1, 0.1}, 0.3); got != 0.1 {
		t.Fatalf("quantile of equal neighbours = %.17g, want exactly 0.1", got)
	}
}
