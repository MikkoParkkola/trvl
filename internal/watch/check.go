package watch

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/MikkoParkkola/trvl/internal/hotelarb"
	"github.com/MikkoParkkola/trvl/internal/pricealert"
)

// IsValidCurrencyFormat reports whether c (already trimmed+uppercased) looks
// like an ISO-4217 alphabetic code: exactly three letters A-Z. Prior rounds
// only trimmed and uppercased provider currency strings, so a malformed value
// like "EU R" passed through as if it were a real currency code -- it is
// non-empty, so it satisfies every `currency != w.Currency` comparison
// downstream and triggers a genuine currency-change reset (clearing alert
// thresholds, purging price history) from a single garbled provider
// response. Reject anything that isn't three letters instead of trusting it.
// Found by GPT second-opinion review, 2026-07-30 (round 20).
//
// Exported (round 22) so Watch.Validate and Store.Add can apply the same
// check to USER-supplied currency at watch-creation/re-watch time -- round
// 21 found provider values were validated but a user could still create or
// re-watch with a malformed currency like "EU R" and trigger a destructive
// reset immediately via applyIntent.
func IsValidCurrencyFormat(c string) bool {
	if len(c) != 3 {
		return false
	}
	for _, r := range c {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

// PriceChecker retrieves the current cheapest price for a route.
// Implementations bridge to flights.SearchFlights or hotels.SearchHotels
// without creating an import dependency from the watch package.
type PriceChecker interface {
	// CheckPrice returns the cheapest price and currency for the given watch.
	// For date-range and route watches, also returns the cheapest date found.
	// Returns 0 price if no results are found (not an error).
	CheckPrice(ctx context.Context, w Watch) (price float64, currency string, cheapestDate string, err error)
}

// RoomChecker retrieves available rooms for a hotel and matches them against criteria.
// Implementations bridge to hotels.GetRoomAvailability without creating an import
// dependency from the watch package.
type RoomChecker interface {
	// CheckRooms returns matching rooms for a room watch. Each returned RoomMatch
	// contains the room name, description, and price. Returns nil if no matches.
	CheckRooms(ctx context.Context, w Watch) ([]RoomMatch, error)
}

// RoomMatch represents a room that matched the watch keywords.
type RoomMatch struct {
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	Price       float64 `json:"price"`
	Currency    string  `json:"currency"`
	Provider    string  `json:"provider,omitempty"`
}

// CheckResult holds the outcome of checking a single watch.
type CheckResult struct {
	Watch                     Watch
	NewPrice                  float64
	Currency                  string
	PrevPrice                 float64
	BelowGoal                 bool    // price dropped below threshold
	PriceDrop                 float64 // negative = price decreased (good)
	CheapestDate              string  // for range/route watches: which date was cheapest
	RoomFound                 bool    // room watch: a matching room was found
	RoomMatches               []RoomMatch
	LastMinuteDeal            bool
	LastMinuteDiscountPercent float64
	// Proactive price-drop alert (innovation #6). PriceDropAlert is true when the
	// fare fell past the configured threshold below the baseline and this is a
	// new, deduplicated event. AlertBaseline / AlertDropPercent describe it.
	PriceDropAlert   bool
	AlertBaseline    float64
	AlertDropPercent float64
	// AlertsClearedByCurrencyChange is true when this check detected a
	// currency mismatch against the watch's prior observation/baseline and,
	// as a side effect, cleared BelowPrice and/or AlertDropAbs so a stale
	// threshold denominated in the old currency doesn't misfire against a
	// price in the new currency. Round 21 found this happened silently --
	// no notification or error told the user their alert threshold was
	// wiped. Callers that render CheckResult to the user (notify.go, MCP
	// JSON DTOs) MUST surface this so the user knows to re-set their
	// threshold. Found by GPT second-opinion review, 2026-07-30 (round 21).
	AlertsClearedByCurrencyChange bool

	// Stale reports that the watch was re-targeted (route, dates or currency)
	// by someone else while this poll was in flight, so the provider's answer
	// was discarded rather than written. Nothing fired: no alert, no webhook,
	// no history point. The next scheduled round polls the new target.
	//
	// Callers should treat this as "no observation this round", not as an
	// error, and must NOT report the price it carries as current.
	Stale bool

	// AttemptError is why the attempt record of this check could not be written
	// (MIK-10965). It is not a provider outcome, so it never sets Error: the
	// check stands, and only the coverage record has a hole.
	AttemptError error

	Error error
}

// CheckAll checks all watches using the provided price checker and records
// results in the store. Pauses 3 seconds between checks to respect API rate limits.
// Returns a result for each watch.
func CheckAll(ctx context.Context, store *Store, checker PriceChecker) []CheckResult {
	return CheckAllWithRooms(ctx, store, checker, nil)
}

// CheckAllWithRooms checks all watches, using the room checker for room-type watches
// and the price checker for flight/hotel watches.
func CheckAllWithRooms(ctx context.Context, store *Store, checker PriceChecker, roomChecker RoomChecker) []CheckResult {
	return checkWatchesWithRoomsAndWebhookContext(ctx, ctx, store, checker, roomChecker, store.List())
}

// CheckAllWithRoomsAndWebhookContext checks all watches while allowing webhook
// delivery to outlive the check timeout. The webhook context should typically be
// a longer-lived parent context that is canceled when the caller is shutting
// down.
//
// Always re-derives its list from store.List() -- every watch, active or
// not. A caller that needs to check only a pre-filtered subset (e.g.
// ActiveWatches) must use CheckWatchesWithRoomsAndWebhookContext instead:
// see that function's doc comment for why this distinction is load-bearing,
// not cosmetic.
func CheckAllWithRoomsAndWebhookContext(checkCtx, webhookCtx context.Context, store *Store, checker PriceChecker, roomChecker RoomChecker) []CheckResult {
	return checkWatchesWithRoomsAndWebhookContext(checkCtx, webhookCtx, store, checker, roomChecker, store.List())
}

// CheckWatchesWithRoomsAndWebhookContext checks exactly the given watches,
// pre-selected by the caller, while allowing webhook delivery to outlive the
// check timeout. Exported so a caller outside this package (e.g. the
// standalone `trvl watch daemon`) can apply its own activity filter (see
// ActiveWatches) before checking, matching the in-process scheduler, which
// filters internally.
//
// This is not an optimization. checkWatchesWithRoomsAndWebhookContext pauses
// 3 seconds between checks and stops as soon as checkCtx's deadline fires; a
// caller that hands it store.List() unfiltered pays that pause for every
// stale watch too, in whatever order the store returns them. A store holding
// many expired watches ahead of one truly active watch can exhaust the
// entire check-cycle timeout before ever reaching the active one -- which
// then goes unchecked for that cycle with no error surfaced, because the
// caller's own active-count (computed separately, before this call) reports
// success regardless of whether the active watch was actually reached in
// time. Passing the SAME filtered slice here that produced that count is
// what closes the gap. Found by adversarial review, 2026-07-28.
func CheckWatchesWithRoomsAndWebhookContext(checkCtx, webhookCtx context.Context, store *Store, checker PriceChecker, roomChecker RoomChecker, watches []Watch) []CheckResult {
	return checkWatchesWithRoomsAndWebhookContext(checkCtx, webhookCtx, store, checker, roomChecker, watches)
}

func checkWatchesWithRoomsAndWebhookContext(checkCtx, webhookCtx context.Context, store *Store, checker PriceChecker, roomChecker RoomChecker, watches []Watch) []CheckResult {
	checkCtx, webhookCtx = normalizeCheckAndWebhookContexts(checkCtx, webhookCtx)

	// One provider call per distinct polled target for the whole round, and
	// single-flight within it, so concurrent checks of one target wait for the
	// in-flight call rather than issuing their own.
	checker = newRoundCache(checker)

	results := make([]CheckResult, 0, len(watches))

	for i, w := range watches {
		if checkCtx.Err() != nil {
			return results // out of time: nothing more is dispatched
		}
		r, ran := checkOnce(checkCtx, webhookCtx, store, checker, roomChecker, w)
		if ran {
			r.AttemptError = recordAttempt(store, r)
		}
		results = append(results, r)

		// Pause between checks to respect rate limits (skip after last).
		if i < len(watches)-1 {
			select {
			case <-checkCtx.Done():
				return results
			case <-time.After(3 * time.Second):
			}
		}
	}
	return results
}

// BoundedOptions tunes CheckAllBounded for synchronous callers (e.g. the MCP
// check_watches tool) that must return within a request deadline rather than
// running as an unbounded background daemon.
type BoundedOptions struct {
	// Concurrency caps how many watches are re-priced in parallel. Defaults to
	// DefaultBoundedConcurrency when <= 0.
	Concurrency int
	// PerWatchTimeout bounds each individual live search. A watch that exceeds it
	// is reported with an explicit timeout Error rather than a fabricated price.
	// Defaults to DefaultBoundedPerWatchTimeout when <= 0.
	PerWatchTimeout time.Duration
	// OwnerScoped limits the round to the watches Owner created (MIK-11359).
	// Unscoped, every watch is checked, as the CLI and the scheduler do.
	Owner       string
	OwnerScoped bool
}

const (
	// DefaultBoundedConcurrency is the default parallelism for CheckAllBounded.
	DefaultBoundedConcurrency = 4
	// DefaultBoundedPerWatchTimeout is the default per-watch deadline.
	DefaultBoundedPerWatchTimeout = 15 * time.Second
)

// CheckAllBounded re-prices every watch concurrently with a per-watch timeout
// and a concurrency cap, recording results in the store. Unlike CheckAll it does
// not pause between checks, making it suitable for synchronous request/response
// callers. Results are returned in the same order as store.List(). A watch whose
// live search exceeds PerWatchTimeout (or whose parent context is canceled) is
// returned with a non-nil Error so callers can render an honest "not checked"
// status instead of a misleading price of 0.
func CheckAllBounded(ctx context.Context, store *Store, checker PriceChecker, roomChecker RoomChecker, opts BoundedOptions) []CheckResult {
	if ctx == nil {
		ctx = context.Background()
	}
	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = DefaultBoundedConcurrency
	}
	perWatch := opts.PerWatchTimeout
	if perWatch <= 0 {
		perWatch = DefaultBoundedPerWatchTimeout
	}

	watches := store.List()
	if opts.OwnerScoped {
		watches = store.ListFor(opts.Owner)
	}
	results := make([]CheckResult, len(watches))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	// Single-flight per polled target: duplicate routes issue one provider call
	// for the round even under concurrency (#509, MULTIPRICE.2).
	checker = newRoundCache(checker)

	for i, w := range watches {
		wg.Add(1)
		go func(i int, w Watch) {
			defer wg.Done()

			// Respect parent cancellation before acquiring a slot.
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[i] = CheckResult{Watch: w, Error: ctx.Err()}
				return
			}
			if ctx.Err() != nil {
				// Both select cases can be ready at once; a cancelled round
				// dispatches nothing.
				results[i] = CheckResult{Watch: w, Error: ctx.Err()}
				return
			}

			// The webhook context is the parent ctx so delivery is not killed by
			// the per-watch search deadline; the check context is bounded.
			checkCtx, cancel := context.WithTimeout(ctx, perWatch)
			defer cancel()
			dispatched := true
			switch {
			case w.IsRoomWatch() && roomChecker != nil:
				results[i] = checkRoomWithWebhookContext(checkCtx, ctx, store, roomChecker, w)
			case w.IsRoomWatch():
				results[i] = CheckResult{Watch: w, Error: fmt.Errorf("room checker not configured")}
				dispatched = false
			default:
				results[i] = checkOneWithWebhookContext(checkCtx, ctx, store, checker, w)
			}
			if dispatched && !opts.OwnerScoped {
				// A round over one owner's watches is not the watcher's round: it
				// must not hide a gap in everyone else's coverage.
				results[i].AttemptError = recordAttempt(store, results[i])
			}
		}(i, w)
	}

	wg.Wait()
	return results
}

// checkOne performs a price check for a single watch.
func checkOne(ctx context.Context, store *Store, checker PriceChecker, w Watch) CheckResult {
	return checkOneWithWebhookContext(ctx, ctx, store, checker, w)
}

func checkOneWithWebhookContext(checkCtx, webhookCtx context.Context, store *Store, checker PriceChecker, w Watch) CheckResult {
	checkCtx, webhookCtx = normalizeCheckAndWebhookContexts(checkCtx, webhookCtx)

	// The poll identity this check is about to ask the provider for, captured
	// BEFORE the call. If the committed record no longer matches it when the
	// answer comes back, the answer is stale and must be discarded rather than
	// applied. See MutateAndRecordPrice's staleness gate.
	pollKey := w.pollKey()

	price, currency, cheapestDate, err := checker.CheckPrice(checkCtx, w)
	if err != nil {
		return CheckResult{Watch: w, Error: err}
	}
	// Currency codes are provider-supplied (IP/market-driven, not
	// user-selectable -- see round 14's finding above) and arrive with no
	// guaranteed case. w.Currency, by contrast, is typically user/API-set and
	// tends to be uppercase. A case difference alone ("eur" vs "EUR") would
	// satisfy every `!=` comparison below and be misread as a real currency
	// change, needlessly zeroing thresholds and invalidating price history.
	// Canonicalize to uppercase once, at the boundary, so every comparison
	// and every persisted w.Currency assignment downstream (including
	// migrate.go's merge/dedup logic and store.go's applyIntent) stays
	// consistent. Found by adversarial review, 2026-07-30 (round 18).
	rawCurrency := currency
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if price > 0 && currency != "" && !IsValidCurrencyFormat(currency) {
		// A non-empty value that survives trim+uppercase but isn't a
		// three-letter code (e.g. "EU R") is exactly as unusable as
		// whitespace-garbage, and must be rejected the same way -- accepting
		// it would satisfy the mismatch comparisons below and clear alert
		// thresholds / purge history from a single malformed provider
		// response. Found by GPT second-opinion review, 2026-07-30 (round 20).
		return CheckResult{Watch: w, Error: fmt.Errorf("checker returned malformed currency %q for price %v", rawCurrency, price)}
	}
	if price > 0 && currency == "" && rawCurrency != "" {
		// The provider returned a non-empty but unusable currency (e.g.
		// whitespace-only). Falling through would make currencyMismatch's
		// `currency != ""` check treat this exactly like "provider omitted
		// currency" and skip the mismatch guard entirely -- silently
		// persisting an empty currency and comparing this price against
		// whatever currency the watch was already in. Reject the quote
		// instead of guessing. Found by GPT second-opinion review,
		// 2026-07-30 (round 18).
		return CheckResult{Watch: w, Error: fmt.Errorf("checker returned unusable currency %q for price %v", rawCurrency, price)}
	}
	// Round 19 found a genuinely absent currency (provider gave none at
	// all, not whitespace-garbage) was still accepted below at
	// `w.Currency = currency`, silently overwriting an already-known
	// watch currency with "" -- distinct from the whitespace-garbage case
	// above, which only fires when the provider sent SOMETHING unusable.
	// A provider that simply omits currency on an established watch must
	// not blank out what we already know. Found by GPT second-opinion
	// review, 2026-07-30 (round 19).
	if price > 0 && currency == "" && w.Currency != "" {
		return CheckResult{Watch: w, Error: fmt.Errorf("checker returned no currency for price %v on a watch already tracking %s", price, w.Currency)}
	}

	result := CheckResult{
		Watch:        w,
		NewPrice:     price,
		Currency:     currency,
		PrevPrice:    w.LastPrice,
		CheapestDate: cheapestDate,
	}

	if price > 0 {
		// Everything below -- the currency decision, the threshold wipes, the
		// observation resets and the derived result signals -- is computed
		// INSIDE the store transaction, against the committed record, not
		// against the copy taken before the provider call.
		//
		// That placement is the fix for a data-loss race found by adversarial
		// review (2026-08-02). The old shape decided "the currency changed"
		// from the pre-provider snapshot and replayed the consequences onto
		// freshly reloaded state. If another process performed that same
		// migration while this check was in flight, the replay zeroed the
		// threshold that process had just re-set and purged the history it had
		// just written in the new currency. A field-scoped write does not help
		// when the DECISION is stale; only the decision moving under the lock
		// does.
		//
		// TRVL.STORE.TXN.4 still holds: this callback is pure bookkeeping. The
		// provider round trip already happened above.
		var (
			alert         pricealert.Alert
			alertFired    bool
			alertsCleared bool
			prevPrice     float64
			priceDrop     float64
			belowGoal     bool
			lastMinute    bool
			lastMinutePct float64
		)
		saved, applied, err := store.MutateAndRecordPrice(w.ID, pollKey, price, currency, func(cur *Watch) (bool, bool) {
			prevPrice = cur.LastPrice

			// Round 18: cur.LastPrice == 0 is not a reliable "no prior
			// observation" signal on its own. dedupWatchesLocked's merge
			// (migrate.go) can recompute a survivor's LowestPrice from a
			// duplicate it merges away without touching the survivor's own
			// LastPrice, leaving LastPrice == 0 beside a nonzero LowestPrice --
			// a real prior observation this guard would otherwise miss, letting
			// a currency-mismatched poll compare a NEW-currency price against
			// the OLD-currency LowestPrice.
			hasPriorObservation := cur.LastPrice > 0 || cur.LowestPrice > 0
			// Round 19: cur.Currency == "" is NOT a safe "no mismatch possible"
			// signal once there is prior history. Load normalizes a legacy
			// whitespace-only stored currency to "", so a watch can carry real
			// history denominated in an unknown currency while reading empty.
			unknownCurrencyWithHistory := cur.Currency == "" && hasPriorObservation
			currencyMismatch := currency != "" && ((cur.Currency != "" && cur.Currency != currency) || unknownCurrencyWithHistory)

			// A mismatch on a watch that HAS history is not believed until a
			// second consecutive poll agrees (trvl#546, trvl#550).
			//
			// Providers intermittently return no price in the requested currency
			// at all. Treating one such poll as a currency change wipes the
			// watch's accumulated history and clears its thresholds, and if the
			// provider recovers next poll the same reset fires in reverse -- so a
			// flapping provider destroys that history over and over.
			//
			// The asymmetry decides it: the loss is permanent, while waiting one
			// poll costs almost nothing, because a mismatched poll already skips
			// the threshold comparison below. The wait forfeits alerts this poll
			// was never going to produce.
			//
			// Two polls, not three: the second is where the evidence is, and a
			// third only doubles the window before a genuine switch takes effect.
			//
			// A watch with no prior observation adopts immediately -- nothing to
			// protect, and refusing would leave a new watch unable to establish a
			// currency at all, which is why an earlier short-circuit at the
			// provider-selection layer was reverted.
			currencyConfirmed := true
			if hasPriorObservation && currencyMismatch {
				if cur.PendingCurrency == currency {
					cur.PendingCurrencyPolls++
				} else {
					cur.PendingCurrency = currency
					cur.PendingCurrencyPolls = 1
				}
				currencyConfirmed = cur.PendingCurrencyPolls >= currencyChangeConfirmPolls
			} else {
				// The currency agrees again, or there is no history to protect.
				// Any half-formed suspicion is dropped: the counter tracks
				// CONSECUTIVE disagreement, so one matching poll resets it.
				// Without this a watch could bank one dissent per month and
				// eventually flip on unrelated blips months apart.
				cur.PendingCurrency = ""
				cur.PendingCurrencyPolls = 0
			}

			if currencyMismatch && !currencyConfirmed {
				// Unconfirmed. Record that the check happened and the pending
				// counter above, and write nothing else -- no threshold clear, no
				// observation reset, no adopted currency, and no price point.
				//
				// Bailing here rather than further down is the whole point. The
				// first cut returned after the threshold-clearing block had
				// already run, so the gate deferred the reset one field at a time
				// -- the user's target was still cleared on a single odd poll.
				// Caught by TRVL.CURRENCY.CONFIRM.1.
				cur.LastCheck = time.Now()
				return false, false
			}

			currencyChanged := hasPriorObservation && currencyMismatch && currencyConfirmed
			firstQuoteMismatch := !hasPriorObservation && currencyMismatch
			// An UNCONFIRMED mismatch still skips the threshold checks: the quote
			// is in the wrong currency whether or not it turns out to be a real
			// change, so comparing it against the stored threshold would be
			// exactly the currency-blind comparison trvl#545 exists to stop.
			skipThresholdChecks := currencyMismatch || firstQuoteMismatch

			// Signals derived from the committed prior price and the committed
			// threshold. Deriving them from the stale copy let a late poll
			// recompute a drop against a price a concurrent check had already
			// advanced, and fire a second webhook for one move.
			if cur.LastPrice > 0 {
				priceDrop = price - cur.LastPrice
			}
			if !skipThresholdChecks {
				if signal := detectWatchLastMinuteDeal(*cur, price); signal.Triggered {
					lastMinute = true
					lastMinutePct = signal.DiscountPercent
				}
				if cur.BelowPrice > 0 && price <= cur.BelowPrice {
					belowGoal = true
				}
			}

			if currencyMismatch {
				// Round 21: record that a REAL threshold was lost, so notify.go
				// and the MCP DTO can say so. Silently wiping BelowPrice left
				// users with no way to know short of noticing alerts stopped.
				if cur.BelowPrice > 0 || cur.AlertDropAbs > 0 {
					alertsCleared = true
				}
				// Round 16: BelowPrice/AlertDropAbs are absolute and
				// currency-denominated, so they cannot survive ANY currency
				// adoption -- not merely a change with prior observations.
				cur.BelowPrice = 0
				// Round 17: zeroing AlertDropAbs when it is the watch's ONLY
				// threshold leaves Threshold.effective() reading both limbs as
				// zero and silently substituting DefaultDropPercent -- a policy
				// the user never chose. Mark it pending reconfirmation so the
				// Evaluate below suspends alerting until applyIntent supplies a
				// fresh threshold.
				if cur.AlertDropAbs > 0 && cur.AlertDropPct <= 0 {
					cur.AlertDropAbsClearedByCurrency = true
				}
				cur.AlertDropAbs = 0
			}
			if currencyChanged {
				cur.LowestPrice = 0
				cur.CheapestDate = ""
				cur.BaselinePrice = 0
				cur.LastAlertedPrice = 0
				// Round 15: PrevPrice was captured above in the OLD currency.
				// Left as-is it surfaces an old-currency price beside this
				// result's NEW currency -- MCP and the notifier read
				// PrevPrice+Currency as one pair -- and a transition the
				// notifier cannot express renders as "unchanged". Mask it so
				// callers see "no comparable prior price".
				prevPrice = 0
				priceDrop = 0
			}

			cur.LastCheck = time.Now()
			cur.LastPrice = price
			cur.Currency = currency
			if cheapestDate != "" {
				cur.CheapestDate = cheapestDate
			}
			if cur.LowestPrice == 0 || price < cur.LowestPrice {
				cur.LowestPrice = price
			}

			// Proactive price-drop alert: capture/track a baseline and fire
			// exactly one alert when the fare falls past the configured
			// threshold. State is stored on the watch so it survives daemon
			// restarts and reloads.
			//
			// Round 17 guard, reading cur: when AlertDropAbs was force-zeroed as
			// the watch's only threshold, skip Evaluate entirely rather than let
			// Threshold.effective() substitute DefaultDropPercent.
			if !(cur.AlertDropAbsClearedByCurrency && cur.AlertDropPct <= 0 && cur.AlertDropAbs <= 0) {
				state, a, fired := pricealert.Evaluate(
					pricealert.State{Baseline: cur.BaselinePrice, LastAlertedAt: cur.LastAlertedPrice},
					price,
					pricealert.Threshold{DropPercent: cur.AlertDropPct, DropAbsolute: cur.AlertDropAbs},
				)
				cur.BaselinePrice = state.Baseline
				cur.LastAlertedPrice = state.LastAlertedAt
				alert, alertFired = a, fired
			}

			// Purge decided here, from committed state: if another process
			// already migrated this watch, cur.Currency now matches the quote,
			// currencyChanged is false, and its new-currency history survives.
			return currencyChanged, true
		})
		if err != nil {
			result.Error = fmt.Errorf("update watch and record price: %w", err)
			return result
		}
		if !applied {
			// The watch was re-targeted while this poll was in flight, so the
			// quote answers a stale question. Report the committed record and
			// fire nothing: no alert, no webhook, no history point. The next
			// scheduled round polls the new target.
			result.Watch = saved
			result.Stale = true
			return result
		}
		result.PrevPrice = prevPrice
		result.PriceDrop = priceDrop
		result.BelowGoal = belowGoal
		result.LastMinuteDeal = lastMinute
		result.LastMinuteDiscountPercent = lastMinutePct
		result.AlertsClearedByCurrencyChange = alertsCleared
		if alertFired {
			result.PriceDropAlert = true
			result.AlertBaseline = alert.Baseline
			result.AlertDropPercent = alert.DropPercent
		}
		w = saved

		// Update the result's watch to reflect saved state.
		result.Watch = w

		// Fire webhook on price drop. The webhook context can outlive the check
		// timeout, but should still be canceled when the scheduler stops.
		if result.PriceDrop < 0 || result.LastMinuteDeal {
			go fireWebhook(webhookCtx, result)
		}
	}

	return result
}

func detectWatchLastMinuteDeal(w Watch, currentPrice float64) hotelarb.LastMinuteSignal {
	if !w.LastMinuteMode || w.Type != "hotel" {
		return hotelarb.LastMinuteSignal{}
	}
	checkIn := w.DepartDate
	if checkIn == "" {
		checkIn = w.DepartFrom
	}
	parsed, err := time.Parse(watchDateLayout, checkIn)
	if err != nil {
		return hotelarb.LastMinuteSignal{}
	}
	return hotelarb.DetectLastMinuteDeal(time.Now(), parsed, w.LastPrice, currentPrice, hotelarb.LastMinuteOptions{
		DropPercentThreshold: w.LastMinuteDropPct,
	})
}

// checkRoom performs a room availability check for a room watch.
func normalizeCheckAndWebhookContexts(checkCtx, webhookCtx context.Context) (context.Context, context.Context) {
	if checkCtx == nil {
		checkCtx = context.Background()
	}
	if webhookCtx == nil {
		webhookCtx = checkCtx
	}
	return checkCtx, webhookCtx
}
