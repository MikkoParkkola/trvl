package flights

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MikkoParkkola/trvl/internal/batchexec"
	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/cache"
	"github.com/MikkoParkkola/trvl/internal/models"
)

func freshFlightNegCache(t *testing.T) {
	t.Helper()
	t.Setenv("TRVL_NEGCACHE", "1")
	flightNegCache = cache.NewNegativeCache(flightNegCacheTTL)
	t.Cleanup(func() { flightNegCache = cache.NewNegativeCache(flightNegCacheTTL) })
}

func freshFlightBreaker(t *testing.T) {
	t.Helper()
	prev := flightBreaker
	flightBreaker = breaker.New()
	t.Cleanup(func() { flightBreaker = prev })
}

func skippedRyanair(ran *atomic.Int32) func(context.Context) providerOutcome {
	return func(context.Context) providerOutcome {
		ran.Add(1)
		return providerOutcome{status: models.ProviderStatus{ID: "ryanair", Status: models.StatusSkipped}}
	}
}

// A request the carrier cannot serve (round trip, non-economy, ...) is
// answered by the carrier's own skip, never by a cached "no flights" (#873).
func TestFlightNegCache_IneligibleRequestSkipsTheCache(t *testing.T) {
	freshFlightNegCache(t)
	flightNegCache.Mark(flightNegKey("ryanair", "HEL", "AGP", "2026-07-15", 1))

	var ran atomic.Int32
	out := carrierTask("ryanair", false, "HEL", "AGP", "2026-07-15", 1, skippedRyanair(&ran)).run(context.Background())
	if ran.Load() != 1 || out.status.Status != models.StatusSkipped {
		t.Errorf("ran %d times, status %q; want the carrier's own skipped status", ran.Load(), out.status.Status)
	}
}

// No flights on one day says nothing about the next day on the same route.
func TestFlightNegCache_IsPerDate(t *testing.T) {
	freshFlightNegCache(t)
	var ran atomic.Int32
	empty := func(context.Context) providerOutcome {
		ran.Add(1)
		return providerOutcome{succeeded: true, status: models.ProviderStatus{Status: models.StatusCheckedNoHit}}
	}
	carrierTask("ryanair", true, "HEL", "AGP", "2026-07-15", 1, empty).run(context.Background())
	carrierTask("ryanair", true, "HEL", "AGP", "2026-07-16", 1, empty).run(context.Background())
	if ran.Load() != 2 {
		t.Errorf("provider ran %d times for two different dates, want 2", ran.Load())
	}
	carrierTask("ryanair", true, "HEL", "AGP", "2026-07-15", 1, empty).run(context.Background())
	if ran.Load() != 2 {
		t.Errorf("a repeat of the same date ran the provider again (%d runs)", ran.Load())
	}
}

// A cached answer is not a live one: it must not close the breaker on a
// carrier that keeps failing elsewhere.
func TestRunProviderTasks_CacheHitLeavesBreakerAlone(t *testing.T) {
	freshFlightNegCache(t)
	freshFlightBreaker(t)
	flightNegCache.Mark(flightNegKey("ryanair", "HEL", "AGP", "2026-07-15", 1))
	for i := 0; i < breaker.DefaultThreshold-1; i++ {
		flightBreaker.RecordFailure("ryanair")
	}
	var ran atomic.Int32
	tasks := []providerTask{carrierTask("ryanair", true, "HEL", "AGP", "2026-07-15", 1, skippedRyanair(&ran))}
	out := runProviderTasks(context.Background(), tasks, 1, time.Second)
	if out[0].status.Status != models.StatusCheckedNoHit || ran.Load() != 0 {
		t.Fatalf("want a cache hit, got status %q after %d runs", out[0].status.Status, ran.Load())
	}
	flightBreaker.RecordFailure("ryanair")
	if !flightBreaker.Tripped("ryanair") {
		t.Error("the cache hit reset the breaker's failure count")
	}
}

// A skip makes no upstream call either, so it leaves the breaker alone too.
func TestRunProviderTasks_SkipLeavesBreakerAlone(t *testing.T) {
	freshFlightBreaker(t)
	for i := 0; i < breaker.DefaultThreshold-1; i++ {
		flightBreaker.RecordFailure("ryanair")
	}
	var ran atomic.Int32
	runProviderTasks(context.Background(), []providerTask{{name: "ryanair", local: true, run: skippedRyanair(&ran)}}, 1, time.Second)
	flightBreaker.RecordFailure("ryanair")
	if !flightBreaker.Tripped("ryanair") {
		t.Error("a skipped outcome reset the breaker's failure count")
	}
}

// With the breaker open, a request the carrier cannot serve still reads as
// skipped: "retry later" would be wrong advice for it.
func TestRunProviderTasks_IneligibleBypassesOpenBreaker(t *testing.T) {
	freshFlightBreaker(t)
	for i := 0; i < breaker.DefaultThreshold; i++ {
		flightBreaker.RecordFailure("ryanair")
	}
	var ran atomic.Int32
	out := runProviderTasks(context.Background(), []providerTask{{name: "ryanair", local: true, run: skippedRyanair(&ran)}}, 1, time.Second)
	if out[0].status.Status != models.StatusSkipped {
		t.Errorf("status %q, want skipped", out[0].status.Status)
	}
}

// A flight with no seats for nine travellers may still have seats for one.
func TestFlightNegKey_IncludesPartySize(t *testing.T) {
	if flightNegKey("ryanair", "HEL", "AGP", "2026-07-15", 9) == flightNegKey("ryanair", "HEL", "AGP", "2026-07-15", 1) {
		t.Error("party size is not part of the negative-cache key")
	}
}

// Through the real wiring: a round trip with a cached Wizz Air miss on the
// outbound date reads as Wizz Air's own skip, without a network call: the
// return date alone makes the request ineligible.
func TestCarrierTask_RoundTripIgnoresCachedMiss(t *testing.T) {
	freshFlightNegCache(t)
	freshFlightBreaker(t)
	flightNegCache.Mark(flightNegKey("wizzair", "HEL", "TLL", "2026-09-01", 1))
	client := batchexec.SharedClient()
	opts := SearchOptions{ReturnDate: "2026-09-08", Adults: 1}
	task := carrierTask("wizzair", wizzairSearchEligible(client, opts), "HEL", "TLL", "2026-09-01", 1, func(ctx context.Context) providerOutcome {
		return runWizzairProvider(ctx, client, "HEL", "TLL", "2026-09-01", "EUR", opts)
	})
	out := runProviderTasks(context.Background(), []providerTask{task}, 1, time.Second)
	if out[0].status.Status != models.StatusSkipped {
		t.Errorf("status %q, want skipped", out[0].status.Status)
	}
}

// When the whole search is cancelled, the resulting timeouts are the caller's,
// not the provider's, and must not push its breaker toward tripping.
func TestRunProviderTasks_CancelledSearchLeavesBreakerAlone(t *testing.T) {
	freshFlightBreaker(t)
	for i := 0; i < breaker.DefaultThreshold-1; i++ {
		flightBreaker.RecordFailure("ryanair")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	blocked := func(ctx context.Context) providerOutcome {
		<-ctx.Done()
		return providerOutcome{err: ctx.Err(), status: models.ProviderStatus{Status: models.StatusTimeout}}
	}
	runProviderTasks(ctx, []providerTask{{name: "ryanair", run: blocked}}, 1, time.Second)
	if flightBreaker.Tripped("ryanair") {
		t.Error("a cancelled search counted as a provider failure")
	}
	flightBreaker.RecordFailure("ryanair")
	if !flightBreaker.Tripped("ryanair") {
		t.Error("the cancelled search wiped the failures recorded before it")
	}

	// A healthy answer that arrives in a cancelled search must not reset the
	// breaker either (#888). The answer and the cancelled deadline are both
	// ready, so the select picks either; repeating makes the healthy branch
	// certain to be taken at least once.
	healthy := func(context.Context) providerOutcome {
		return providerOutcome{status: models.ProviderStatus{Status: models.StatusCheckedHit}}
	}
	for n := 0; n < 50; n++ {
		freshFlightBreaker(t)
		for i := 0; i < breaker.DefaultThreshold-1; i++ {
			flightBreaker.RecordFailure("ryanair")
		}
		runProviderTasks(ctx, []providerTask{{name: "ryanair", run: healthy}}, 1, time.Second)
		flightBreaker.RecordFailure("ryanair")
		if !flightBreaker.Tripped("ryanair") {
			t.Fatalf("run %d: a healthy answer in a cancelled search reset the breaker", n)
		}
	}
}

// A remembered miss is resolved when the task is built, so even a provider
// slice that has already run out cannot turn it into a timeout or a breaker
// strike.
func TestCarrierTask_CacheHitBeatsAnExpiredDeadline(t *testing.T) {
	freshFlightNegCache(t)
	freshFlightBreaker(t)
	flightNegCache.Mark(flightNegKey("ryanair", "HEL", "AGP", "2026-07-15", 1))
	for i := 0; i < breaker.DefaultThreshold-1; i++ {
		flightBreaker.RecordFailure("ryanair")
	}
	var ran atomic.Int32
	task := carrierTask("ryanair", true, "HEL", "AGP", "2026-07-15", 1, skippedRyanair(&ran))
	if !task.local {
		t.Fatal("a warm cache hit was built as a timed upstream task")
	}
	out := runProviderTasks(context.Background(), []providerTask{task}, 1, 0)
	if out[0].status.Status != models.StatusCheckedNoHit || ran.Load() != 0 {
		t.Fatalf("status %q after %d runs, want the remembered checked_no_hit", out[0].status.Status, ran.Load())
	}
	if flightBreaker.Tripped("ryanair") {
		t.Error("the cache hit counted as a failure")
	}
	flightBreaker.RecordFailure("ryanair")
	if !flightBreaker.Tripped("ryanair") {
		t.Error("the cache hit reset the breaker's failure count")
	}
}

// With the breaker open, a remembered "no flights" is still a true answer and
// is reported as such; it does not touch the breaker.
func TestCarrierTask_CacheHitWithOpenBreaker(t *testing.T) {
	freshFlightNegCache(t)
	freshFlightBreaker(t)
	flightNegCache.Mark(flightNegKey("ryanair", "HEL", "AGP", "2026-07-15", 1))
	for i := 0; i < breaker.DefaultThreshold; i++ {
		flightBreaker.RecordFailure("ryanair")
	}
	var ran atomic.Int32
	out := runProviderTasks(context.Background(), []providerTask{carrierTask("ryanair", true, "HEL", "AGP", "2026-07-15", 1, skippedRyanair(&ran))}, 1, time.Second)
	if out[0].status.Status != models.StatusCheckedNoHit || ran.Load() != 0 {
		t.Errorf("status %q after %d runs, want the remembered checked_no_hit", out[0].status.Status, ran.Load())
	}
	if !flightBreaker.Tripped("ryanair") {
		t.Error("the cache hit closed the open breaker")
	}
}
