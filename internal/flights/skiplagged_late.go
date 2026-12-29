package flights

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// Skiplagged needs 8 to 14 seconds for a search and often has the cheapest
// fare. A caller that can add fares to an answer already given shows the other
// sources' prices first and gets Skiplagged's from the same request (LateFares).

// skiplaggedWait is how long such a caller waits for Skiplagged before it shows
// what the others found. Together with the savings pass it stays within
// answerTime. Tests shorten it.
var skiplaggedWait = 5 * time.Second

// skiplaggedKept is how long an answer is given again to the same question. An
// answer older than skiplaggedFresh is shown with its age.
const (
	skiplaggedKept  = 5 * time.Minute
	skiplaggedFresh = time.Minute
)

var errStillAnswering = errors.New("still answering when the prices were shown")

type lateFaresKey struct{}

// lateFares is one search that may leave Skiplagged behind; priced is closed
// when another source has a fare to show.
type lateFares struct {
	priced chan struct{}
	once   sync.Once
}

// WithLateFares marks ctx as one search whose caller calls LateFares when
// FaresLate says so.
func WithLateFares(ctx context.Context) context.Context {
	return context.WithValue(ctx, lateFaresKey{}, &lateFares{priced: make(chan struct{})})
}

func withoutLateFares(ctx context.Context) context.Context {
	return context.WithValue(ctx, lateFaresKey{}, (*lateFares)(nil))
}

// lateFaresOf is the mark of a search that may leave Skiplagged behind, or nil.
// A timeout the user chose says how long to wait, so that search may not.
func lateFaresOf(ctx context.Context, opts SearchOptions) *lateFares {
	mark, _ := ctx.Value(lateFaresKey{}).(*lateFares)
	if _, chosen := explicitProviderTimeout(opts.ProviderTimeout); chosen {
		return nil
	}
	return mark
}

// fareFound tells a waiting Skiplagged that the search has something to show:
// a priced fare that passes the search's filters, in every one of lists, and
// together within the budget.
func fareFound(ctx context.Context, opts SearchOptions, lists ...[]models.FlightResult) {
	mark, _ := ctx.Value(lateFaresKey{}).(*lateFares)
	if mark == nil {
		return
	}
	total := 0.0
	for _, fares := range lists {
		kept := filterFlightResults(slices.Clone(fares), opts)
		best := models.CheapestPriced(kept)
		if best < 0 {
			return
		}
		total += kept[best].Price
	}
	if opts.MaxPrice > 0 && total > float64(opts.MaxPrice) {
		return
	}
	mark.once.Do(func() { close(mark.priced) })
}

// tellingFares is tasks, each reporting the fares it found.
func tellingFares(ctx context.Context, opts SearchOptions, tasks []providerTask) []providerTask {
	for i, task := range tasks {
		tasks[i].run = func(taskCtx context.Context) providerOutcome {
			out := task.run(taskCtx)
			fareFound(ctx, opts, out.flights)
			return out
		}
	}
	return tasks
}

// FaresLate reports whether a source was still answering when res was made.
func FaresLate(res *models.FlightSearchResult) bool {
	return res != nil && slices.ContainsFunc(res.ProviderStatuses, func(st models.ProviderStatus) bool {
		return st.FixHintCode == models.FixHintLateFares
	})
}

type joinOnlyKey struct{}

// LateFares waits for the source a search left behind, under the same filters
// as that search. It joins the request already sent and never sends another.
func LateFares(ctx context.Context, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	opts.defaults() // the request already sent has them
	res, err := SearchProviders(context.WithValue(ctx, joinOnlyKey{}, true), []string{"skiplagged"}, origin, destination, date, opts)
	if res != nil && opts.ReturnDate != "" {
		// A one-way fare is not cheaper than a return; the search leaves it out too.
		oneWay := func(f models.FlightResult) bool { return !coversBothWays(f) }
		res.Flights = slices.DeleteFunc(res.Flights, oneWay)
		res.UnrankedFares = slices.DeleteFunc(res.UnrankedFares, oneWay)
		res.Count = len(res.Flights)
	}
	return res, err
}

func lateSkiplaggedStatus(id, name string) models.ProviderStatus {
	return models.ProviderStatus{
		ID: id, Name: name, Status: models.StatusTimeout, Error: errStillAnswering.Error(),
		FixHintCode: models.FixHintLateFares,
		FixHint:     "still answering, and often cheaper; search again with provider=skiplagged to get its fares",
	}
}

// skiplaggedCall is one request and, once done is closed, its answer.
type skiplaggedCall struct {
	done  chan struct{}
	res   *models.FlightSearchResult
	err   error
	ended time.Time
}

var (
	skiplaggedMu    sync.Mutex
	skiplaggedCalls = map[string]*skiplaggedCall{}
)

// shareSkiplagged answers from the one request for this question: the one in
// flight, one that answered within skiplaggedKept, or a new one. The request
// runs on its own clock, so a caller that leaves does not end it.
func shareSkiplagged(ctx context.Context, origin, destination, date string, opts SearchOptions) (*models.FlightSearchResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	timeout := EffectiveProviderTimeout(opts.ProviderTimeout)
	args, err := json.Marshal(buildSkiplaggedFlightSearchArgs(origin, destination, date, opts))
	if err != nil {
		return nil, fmt.Errorf("skiplagged: marshal search: %w", err)
	}
	key := fmt.Sprintf("%s|%s|%s", skiplaggedEndpoint, timeout, args)

	skiplaggedMu.Lock()
	for k, c := range skiplaggedCalls {
		if !c.ended.IsZero() && time.Since(c.ended) > skiplaggedKept {
			delete(skiplaggedCalls, k)
		}
	}
	call, asked := skiplaggedCalls[key]
	if !asked && ctx.Value(joinOnlyKey{}) != nil { // it failed, and was forgotten
		skiplaggedMu.Unlock()
		return nil, errors.New("skiplagged: the search failed after the prices were shown")
	}
	if !asked {
		call = &skiplaggedCall{done: make(chan struct{})}
		skiplaggedCalls[key] = call
		go func() {
			own, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
			defer cancel()
			out := runRecovered(own, providerTask{name: "skiplagged", run: func(ctx context.Context) providerOutcome {
				res, err := askSkiplagged(ctx, origin, destination, date, opts)
				return providerOutcome{result: res, err: err}
			}})
			skiplaggedMu.Lock()
			defer skiplaggedMu.Unlock()
			call.res, call.err, call.ended = out.result, out.err, time.Now()
			if out.err != nil {
				delete(skiplaggedCalls, key)
			}
			close(call.done)
		}()
	}
	skiplaggedMu.Unlock()

	if mark := lateFaresOf(ctx, opts); mark != nil {
		select {
		case <-call.done:
		case <-ctx.Done():
		case <-time.After(skiplaggedWait):
			select {
			case <-call.done:
			case <-ctx.Done():
			case <-mark.priced:
				return nil, errStillAnswering
			}
		}
	}
	select {
	case <-call.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	res := cloneFlightSearchResult(call.res)
	if res != nil && time.Since(call.ended) > skiplaggedFresh {
		res.PageRetrievedAt = call.ended
	}
	return res, call.err
}

// skiplaggedPause is the time a refusal named, for the endpoint that named it.
type skiplaggedPause struct {
	endpoint string
	until    time.Time
}

var skiplaggedRefusedUntil atomic.Pointer[skiplaggedPause]

// noteSkiplaggedRefusal keeps the latest time a refusal named.
func noteSkiplaggedRefusal(after time.Duration) {
	skiplaggedMu.Lock()
	defer skiplaggedMu.Unlock()
	p := &skiplaggedPause{endpoint: skiplaggedEndpoint, until: time.Now().Add(after)}
	if old := skiplaggedRefusedUntil.Load(); old == nil || old.endpoint != p.endpoint || p.until.After(old.until) {
		skiplaggedRefusedUntil.Store(p)
	}
}

// skiplaggedRefusal is the last refusal while the time it named has not come.
func skiplaggedRefusal() error {
	p := skiplaggedRefusedUntil.Load()
	if p == nil || !strings.EqualFold(p.endpoint, skiplaggedEndpoint) || !time.Now().Before(p.until) {
		return nil
	}
	return &skiplaggedTransientError{msg: "skiplagged: rate limited (HTTP 429, transient)", after: time.Until(p.until)}
}
