package flights

import (
	"strings"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// dayFail is why one day of a date-range search did not finish (MIK-11488
// row 1.6): the deciding failure text and whether it is expected to pass.
type dayFail struct {
	date      string
	msg       string
	transient bool
}

// dayFailure reads one day's search. It returns nil when the day finished:
// it has a priced fare (the caller checks that first) or every asked source
// answered. Otherwise it returns the first non-transient failure among the
// providers and the search error, else the first transient one, so mixed
// failures are not read as noise. Transience is judged from the failure
// text, as livecheck later judges the range error, so the two agree.
func dayFailure(date string, res *models.FlightSearchResult, err error) *dayFail {
	if f := unconvertedDay(date, res); f != nil {
		return f
	}
	if err == nil && res != nil && res.Success && models.ComputeCompleteness(res.ProviderStatuses).MayClaimExhaustive() {
		return nil
	}
	var first *dayFail
	consider := func(msg string) *dayFail {
		f := newDayFail(date, msg)
		if !f.transient {
			return f
		}
		if first == nil {
			first = f
		}
		return nil
	}
	if res != nil {
		for _, st := range res.ProviderStatuses {
			if st.Error == "" || !dayStatusAsked(st.Status) {
				continue
			}
			if f := consider(st.Error); f != nil {
				return f
			}
		}
	}
	if err != nil {
		if f := consider(err.Error()); f != nil {
			return f
		}
	}
	if first != nil {
		return first
	}
	switch {
	case res == nil:
		return &dayFail{date: date, msg: "flight search returned no result"}
	case res.Error != "":
		return newDayFail(date, res.Error)
	}
	return &dayFail{date: date, msg: "flight search failed"}
}

func newDayFail(date, msg string) *dayFail {
	return &dayFail{date: date, msg: msg, transient: models.TransientReason(models.ClassifyProviderReason(msg))}
}

// unconvertedDay is the failure of a day that found fares and could rank none
// (no exchange rate): the round-trip composer's own reason, not a pairing
// problem and not an empty day. It is nil for every other day.
func unconvertedDay(date string, res *models.FlightSearchResult) *dayFail {
	if res == nil || len(res.Flights) > 0 || len(res.UnrankedFares) == 0 {
		return nil
	}
	for _, st := range res.ProviderStatuses {
		if st.ID == "roundtrip_composer" && strings.HasPrefix(st.Error, unconvertibleFares) {
			return &dayFail{date: date, msg: st.Error}
		}
	}
	return nil
}

// dayStatusAsked reports whether a provider was asked at all; skipped,
// disabled and unconfigured providers carry explanations, not failures.
func dayStatusAsked(status string) bool {
	switch status {
	case models.StatusSkipped, models.StatusDisabled, models.StatusNotConfigured, models.StatusNotAuthorized:
		return false
	}
	return true
}

// rangeFailure picks the failure that describes a range with no priced day:
// the first non-transient day, else the first transient one, else nil (every
// day finished, an honest empty range).
func rangeFailure(fails []*dayFail) *dayFail {
	var first *dayFail
	for _, f := range fails {
		if f == nil {
			continue
		}
		if !f.transient {
			return f
		}
		if first == nil {
			first = f
		}
	}
	return first
}
