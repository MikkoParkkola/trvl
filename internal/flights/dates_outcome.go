package flights

import "github.com/MikkoParkkola/trvl/internal/models"

// dayFail is why one day of a date-range search did not finish (MIK-11488
// row 1.6): the deciding failure text and whether it is expected to pass.
type dayFail struct {
	date      string
	msg       string
	transient bool
}

// dayFailure reads one day's search. It returns nil when the day finished:
// it has a priced fare (the caller checks that first) or every asked source
// answered. Otherwise it returns the first non-transient provider failure,
// else the first transient one, so mixed failures are not read as noise.
func dayFailure(date string, res *models.FlightSearchResult, err error) *dayFail {
	if err != nil {
		return newDayFail(date, err.Error())
	}
	if res == nil {
		return &dayFail{date: date, msg: "flight search returned no result"}
	}
	if res.Success && models.ComputeCompleteness(res.ProviderStatuses).MayClaimExhaustive() {
		return nil
	}
	var first *dayFail
	for _, st := range res.ProviderStatuses {
		if st.Error == "" || !dayStatusAsked(st.Status) {
			continue
		}
		f := &dayFail{date: date, msg: st.Error, transient: models.TransientReason(st.EffectiveReason())}
		if !f.transient {
			return f
		}
		if first == nil {
			first = f
		}
	}
	if first != nil {
		return first
	}
	if res.Error != "" {
		return newDayFail(date, res.Error)
	}
	return &dayFail{date: date, msg: "flight search failed"}
}

func newDayFail(date, msg string) *dayFail {
	return &dayFail{date: date, msg: msg, transient: models.TransientReason(models.ClassifyProviderReason(msg))}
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
