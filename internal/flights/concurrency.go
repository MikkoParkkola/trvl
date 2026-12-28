package flights

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/MikkoParkkola/trvl/internal/breaker"
	"github.com/MikkoParkkola/trvl/internal/models"
	"github.com/MikkoParkkola/trvl/internal/searchctx"
	"golang.org/x/sync/errgroup"
)

// flightBreaker protects the secondary-provider fan-out: a provider that fails
// (errors, timeouts, rate-limits) DefaultThreshold times in a row is skipped
// for the cooldown instead of being retried on every search, then probed again
// once the cooldown elapses. It is keyed by providerTask.name. Shared across
// searches by design — a provider's recent health carries between requests.
var flightBreaker = breaker.New()

// outcomeFailed reports whether a provider outcome counts as a breaker failure.
// An explicit error (including the harness-recorded timeout) or a failure-class
// status trips it; an empty-but-healthy or not-configured response does not, so
// a provider that simply has no flights is never penalised.
func outcomeFailed(out providerOutcome) bool {
	if out.err != nil {
		return true
	}
	switch out.status.Status {
	case models.StatusFailed, models.StatusError, models.StatusTimeout, models.StatusRateLimited:
		return true
	}
	return false
}

// outcomeLive reports whether the outcome came from a call to the provider,
// the only kind the breaker should count.
func outcomeLive(out providerOutcome) bool {
	if out.cached {
		return false
	}
	switch out.status.Status {
	case models.StatusSkipped, models.StatusNotConfigured, models.StatusDisabled, models.StatusNotAuthorized:
		return false
	}
	return true
}

// perProviderTimeout bounds how long any single secondary provider may run
// inside the concurrent fan-out. It is shorter than sharedFlightSearchTimeout
// (the whole-search budget) so one slow provider cannot starve the others; a
// provider that exceeds it is reported as a timeout, not silently dropped.
const perProviderTimeout = 20 * time.Second

// providerConcurrencyLimit caps how many secondary providers run at once. It
// mirrors the bounded-concurrency cap used elsewhere (multi.go) so the search
// never opens an unbounded number of simultaneous upstream connections.
const providerConcurrencyLimit = 6

// providerOutcome is the complete result of querying one provider: its flights,
// the status to surface, whether it produced a definitive success, and any
// error (kept for the aggregate error path). It is self-contained so providers
// can run concurrently without sharing mutable state.
type providerOutcome struct {
	flights   []models.FlightResult
	status    models.ProviderStatus
	succeeded bool
	err       error
	// cached marks an answer served from the negative cache, not from the
	// provider: it must not move the breaker.
	cached bool
	// result is the provider's own full result, kept for the explicit-provider
	// path (SearchProviders); the default fan-out leaves it nil.
	result *models.FlightSearchResult
}

// providerTask names a unit of provider work. run is invoked with a
// per-provider timeout context and must be self-contained (no shared writes);
// it returns the outcome rather than mutating caller state. local marks a task
// whose run answers without calling the provider (its skip for a request it
// cannot serve, or a remembered "no flights"): it runs inline, outside the
// breaker and the per-provider timer.
type providerTask struct {
	name  string
	local bool
	run   func(ctx context.Context) providerOutcome
}

// runProviderTasks executes tasks concurrently with bounded parallelism and
// per-task timeout isolation, returning outcomes in the SAME order as the input
// tasks (deterministic), regardless of completion order.
//
// Failure isolation: a task that errors or times out never cancels its peers —
// each task gets its own timeout context derived from ctx, and the errgroup is
// only used for bounded concurrency (the group func always returns nil, so one
// provider's failure does not tear down the others). A task that panics
// yields a failed outcome (runRecovered); the harness
// itself records a deadline outcome when the per-task context expires before the
// task returns.
func runProviderTasks(ctx context.Context, tasks []providerTask, limit int, perTaskTimeout time.Duration) []providerOutcome {
	outcomes := make([]providerOutcome, len(tasks))
	if len(tasks) == 0 {
		return outcomes
	}
	if limit <= 0 {
		limit = len(tasks)
	}

	// Stop waiting while the caller can still use what the others found.
	ctx, stop := searchctx.UntilAnswer(ctx)
	defer stop()

	g := new(errgroup.Group)
	g.SetLimit(limit)
	stops := stopsOf(ctx)

	for i, task := range tasks {
		i, task := i, task
		if task.local {
			// No upstream call: a skip beats "circuit broken", a remembered
			// answer cannot lose a race to a deadline, and neither is a live
			// answer for the breaker to count.
			outcomes[i] = runRecovered(ctx, task)
			continue
		}
		if st, ok := stops.stopped(task.name); ok {
			outcomes[i] = stoppedOutcome(st)
			continue
		}
		if flightBreaker.Tripped(task.name) {
			// Recent failures tripped the breaker; skip the call and report it
			// honestly rather than hammering a provider that keeps failing.
			outcomes[i] = providerOutcome{
				status: models.ProviderStatus{
					ID:      task.name,
					Name:    task.name,
					Status:  models.StatusCircuitBroken,
					Error:   "skipped: recent failures tripped the circuit breaker",
					FixHint: "wait for the cooldown to elapse, then it retries automatically",
				},
			}
			continue
		}
		g.Go(func() error {
			// Checked again where the request starts: a refusal from another
			// day of the sweep may have arrived while this task waited.
			if st, ok := stops.stopped(task.name); ok {
				outcomes[i] = stoppedOutcome(st)
				return nil
			}
			tctx, cancel := context.WithTimeout(ctx, perTaskTimeout)
			defer cancel()

			done := make(chan providerOutcome, 1)
			go func() { done <- runRecovered(tctx, task) }()

			select {
			case out := <-done:
				outcomes[i] = out
			case <-tctx.Done():
				// The provider exceeded its slice of the budget. Record a typed
				// timeout outcome so the result reports "outcome unknown" rather
				// than a fabricated empty. The orphaned goroutine drains into the
				// buffered channel and exits without blocking.
				outcomes[i] = providerOutcome{
					status: models.ProviderStatus{
						ID:     task.name,
						Name:   task.name,
						Status: models.StatusTimeout,
						Error:  tctx.Err().Error(),
					},
					err: tctx.Err(),
				}
			}
			if outcomeLive(outcomes[i]) {
				stops.note(outcomes[i].status)
			}
			// When the answer and the slice's deadline are both ready by the
			// time the select runs, either may win. Both outcomes are honest
			// (a real answer, or "outcome unknown"), so the select decides
			// (#888).
			// A timeout against a budget the caller shortened below the default
			// says nothing about the provider's health, so it must not feed the
			// shared breaker.
			if perTaskTimeout < perProviderTimeout && outcomes[i].status.Status == models.StatusTimeout {
				return nil
			}
			recordBreakerOutcome(ctx, task.name, outcomes[i])
			return nil
		})
	}
	_ = g.Wait()
	return outcomes
}

// runRecovered runs a task and turns a crash into that provider's failure: its
// client parses answers trvl does not control, and one bad answer must not end
// the program.
func runRecovered(ctx context.Context, task providerTask) (out providerOutcome) {
	defer func() {
		if r := recover(); r != nil {
			slog.Debug("flight provider crashed", "provider", task.name, "panic", r, "stack", string(debug.Stack()))
			err := fmt.Errorf("%s crashed on an unexpected answer: %v", task.name, r)
			out = providerOutcome{
				status: models.ProviderStatus{ID: task.name, Name: task.name, Status: models.StatusFailed, Error: err.Error()},
				err:    err,
			}
		}
	}()
	return task.run(ctx)
}

// recordBreakerOutcome feeds a live outcome back to the breaker: a failure
// (error, timeout, rate-limit) advances it toward tripping; any healthy
// response closes it so the provider is retried normally. A cached answer or
// a skip made no upstream call, so it changes nothing; nor does any answer in
// a search the caller cancelled or ran out of time on, which says nothing
// about the provider.
func recordBreakerOutcome(ctx context.Context, name string, out providerOutcome) {
	switch {
	case !outcomeLive(out), ctx.Err() != nil:
	case outcomeFailed(out):
		flightBreaker.RecordFailure(name)
	default:
		flightBreaker.RecordSuccess(name)
	}
}
