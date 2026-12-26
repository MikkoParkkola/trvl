package trip

import (
	"context"
	"time"
)

// primaryWaits makes a multi-city test independent of which leg the scheduler
// runs first (MIK-11488 RT.7). The leg home -> first city waits until the
// other legs have tried their Google page, so a leg that wrongly shares the
// action's grant claims it before the primary and is seen; without the wait,
// the primary could win the race and the unmarked leg would read "not asked".
//
// Only the legs that can run alongside the waiting primary are awaited: the
// optimiser runs at most five legs at once (multicity.go), so a sixth would
// never start while the primary holds its slot.
type primaryWaits struct {
	home, first string
	need        int
	tried       chan struct{}
	timedOut    bool // set by the primary leg; read after the optimiser returned
}

func newPrimaryWaits(home string, cities []string) *primaryWaits {
	others := (len(cities)+1)*len(cities) - 1 // every pair of airports, less the primary
	const alongside = 5 - 1                   // the optimiser's parallel legs, less the primary's own
	// tried has room for every leg, so a leg never blocks on it.
	return &primaryWaits{home: home, first: cities[0], need: min(others, alongside), tried: make(chan struct{}, others+1)}
}

// around runs probe for one leg: the primary after the others, every other
// leg at once, reporting that it has tried.
func (p *primaryWaits) around(ctx context.Context, from, to string, probe func()) {
	if from != p.home || to != p.first {
		probe()
		p.tried <- struct{}{}
		return
	}
	deadline := time.After(5 * time.Second)
	for range p.need {
		select {
		case <-p.tried:
		case <-deadline:
			p.timedOut = true // the test fails on this; it does not hang
			probe()
			return
		case <-ctx.Done():
			return
		}
	}
	probe()
}
