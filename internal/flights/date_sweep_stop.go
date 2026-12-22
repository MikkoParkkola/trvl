package flights

import (
	"context"
	"sync"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// A date sweep asks each provider once per day. When a provider refuses
// (blocked or rate limited), asking it for the remaining days only collects
// more refusals and deepens the block, so the sweep stops asking it. The stop
// belongs to one sweep; the shared circuit breaker keeps its own rule.

// sweepStop records where and why a provider was stopped. key is the
// provider's task name (its status ID); provider is the name shown.
type sweepStop struct {
	key, provider, date, reason, msg string
}

// stopKey is the key a status is stopped under: its ID, which is the
// provider's task name, else its display name.
func stopKey(st models.ProviderStatus) string {
	if st.ID != "" {
		return st.ID
	}
	return st.Name
}

// sweepStops is the stop list of one sweep, shared by its concurrent days.
type sweepStops struct {
	mu    sync.Mutex
	by    map[string]sweepStop
	order []string
}

type sweepStopsKey struct{}
type sweepDayKey struct{}

// withSweepDay names the day a search inside a sweep is for, so a refusal
// can be dated.
func withSweepDay(ctx context.Context, date string) context.Context {
	return context.WithValue(ctx, sweepDayKey{}, date)
}

func stopsOf(ctx context.Context) *sweepStops {
	s, _ := ctx.Value(sweepStopsKey{}).(*sweepStops)
	return s
}

// stopped returns the stop for provider, if the sweep has one.
func (s *sweepStops) stopped(provider string) (sweepStop, bool) {
	if s == nil {
		return sweepStop{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.by[provider]
	return st, ok
}

// note records a refusal; the first one for a provider is kept.
func (s *sweepStops) note(ctx context.Context, st models.ProviderStatus) {
	reason := st.EffectiveReason()
	if s == nil || (reason != models.ReasonBlocked && reason != models.ReasonRateLimited) {
		return
	}
	date, _ := ctx.Value(sweepDayKey{}).(string)
	key, name := stopKey(st), st.Name
	if name == "" {
		name = key
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.by[key]; ok {
		return
	}
	s.by[key] = sweepStop{key: key, provider: name, date: date, reason: reason, msg: st.Error}
	s.order = append(s.order, key)
}

// list returns the stops in the order they happened.
func (s *sweepStops) list() []sweepStop {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sweepStop, 0, len(s.order))
	for _, p := range s.order {
		out = append(out, s.by[p])
	}
	return out
}

// stoppedOutcome is what a stopped provider reports for a later day: it was
// not asked, and that day is therefore not fully searched.
func stoppedOutcome(st sweepStop) providerOutcome {
	return providerOutcome{status: models.ProviderStatus{
		ID:     st.key,
		Name:   st.provider,
		Status: models.StatusRateLimited,
		Reason: st.reason,
		Error:  "not asked: refused earlier in this date range (" + st.date + "): " + st.msg,
	}}
}
