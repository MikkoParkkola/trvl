package route

import (
	"errors"
	"sort"

	"github.com/MikkoParkkola/trvl/internal/models"
)

// mergeRouteStatuses reduces the leg statuses to one per provider. Several
// segments can query one provider; any single failure leaves the route
// incomplete, so the worst outcome is kept. Arrival order varies, hence a
// fixed tie-break and output ordered by provider id.
func mergeRouteStatuses(in []models.ProviderStatus) []models.ProviderStatus {
	worst := map[string]models.ProviderStatus{}
	var ids []string
	for _, st := range in {
		prev, known := worst[st.ID]
		if !known {
			ids = append(ids, st.ID)
		}
		if !known || worseStatus(st, prev) {
			worst[st.ID] = st
		}
	}
	sort.Strings(ids)
	merged := make([]models.ProviderStatus, len(ids))
	for i, id := range ids {
		merged[i] = worst[id]
	}
	return merged
}

// statusRank puts an attempted failure (2) above a skip or missing setup (1),
// and both above an answer (0).
func statusRank(status string) int {
	switch status {
	case models.StatusCheckedHit, models.StatusCheckedNoHit, models.StatusOK:
		return 0
	case models.StatusDisabled, models.StatusSkipped, models.StatusStale, models.StatusNotConfigured:
		return 1
	}
	return 2
}

// worseStatus reports whether a is the worse outcome, with a fixed tie-break.
func worseStatus(a, b models.ProviderStatus) bool {
	if ra, rb := statusRank(a.Status), statusRank(b.Status); ra != rb {
		return ra > rb
	}
	if a.Status != b.Status {
		return a.Status < b.Status
	}
	// On equal outcomes keep the one that explains itself best: more of error
	// and fix hint populated first, then the text decides.
	if ea, eb := explained(a), explained(b); ea != eb {
		return ea > eb
	}
	if a.Error != b.Error {
		return a.Error > b.Error
	}
	return a.FixHint > b.FixHint
}

// explained counts the diagnostic fields a status carries.
func explained(s models.ProviderStatus) int {
	n := 0
	if s.Error != "" {
		n++
	}
	if s.FixHint != "" {
		n++
	}
	return n
}

// legFailure turns a whole-leg search error into one status for the leg, used
// alone when the search returned no statuses and appended when the returned
// ones do not explain the error.
func legFailure(id string, err error) []models.ProviderStatus {
	return []models.ProviderStatus{{ID: id, Name: id, Status: models.ClassifyProviderError(err), Error: err.Error()}}
}

// erroredLegStatuses keeps the statuses a failed leg search returned and adds
// a leg failure when none of them accounts for the error.
func erroredLegStatuses(id string, statuses []models.ProviderStatus, err error) []models.ProviderStatus {
	for _, s := range statuses {
		if statusRank(s.Status) == 2 {
			return statuses
		}
	}
	return append(append([]models.ProviderStatus(nil), statuses...), legFailure(id, err)...)
}

// legStatuses returns a leg search's provider statuses, or one status for the
// whole leg when the search reported none, so an empty leg is never silent.
func legStatuses(id string, statuses []models.ProviderStatus, errMsg string) []models.ProviderStatus {
	if len(statuses) > 0 {
		return statuses
	}
	if errMsg != "" {
		return legFailure(id, errors.New(errMsg))
	}
	return []models.ProviderStatus{{ID: id, Name: id, Status: models.StatusCheckedNoHit}}
}
